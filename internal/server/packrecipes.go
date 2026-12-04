package server

import (
	"errors"
	"log/slog"
	"slices"
	"strings"

	"github.com/golem-mc/golem/internal/server/datapack"
	"github.com/golem-mc/golem/registry"
)

func loadPackRecipes(dirs []string, decoder datapack.ResourceDecoder, skip func(file string, err error), bad *packErrors) (registry.PackRecipes, error) {
	var recipes registry.PackRecipes
	raw, err := datapack.LoadResources(dirs, "recipe", skip)
	if err != nil {
		return recipes, err
	}
	// Sorted so recipes that take the same grid are tried in the same order on every load.
	ids := make([]string, 0, len(raw))
	for id := range raw {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if err := decoder.DecodeRecipe(id, raw[id], &recipes); err != nil {
			if errors.Is(err, datapack.ErrBuiltInRecipeType) {
				slog.Error("Couldn't parse element recipe/" + id + ": " + err.Error())
				continue
			}
			bad.add("recipe", id, err)
			recipes.Dropped = append(recipes.Dropped, id)
		}
	}
	if filters := datapack.LoadFilters(dirs); filters.Any() {
		recipes.Hidden = func(id string) bool {
			ns, path, _ := strings.Cut(id, ":")
			return filters.Builtin(ns, "recipe/"+path+".json")
		}
	}
	return recipes, nil
}

func (s *Server) applyPackRecipes(packs registry.PackRecipes) {
	s.pluginRecipeMu.Lock()
	s.packRecipes = packs
	s.pluginRecipeMu.Unlock()
	recipes := s.layerPluginRecipes(packs)
	layered := !recipes.Empty() || s.packTagsApplied
	if !layered && !s.packRecipesApplied {
		return
	}
	s.packRecipesApplied = layered
	registry.ApplyPackRecipes(recipes)
}
