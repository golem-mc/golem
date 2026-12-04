package server

import (
	"log/slog"
	"strings"

	"github.com/golem-mc/golem/internal/server/datapack"
	"github.com/golem-mc/golem/registry"
)

func loadPackTags(dirs []string, skip func(file string, err error)) (registry.PackTags, error) {
	out := registry.PackTags{}
	filters := datapack.LoadFilters(dirs)
	for _, reg := range registry.PackTagRegistries() {
		dir := strings.TrimPrefix(reg, "minecraft:")
		raw, err := datapack.LoadTags(dirs, dir, skip)
		if err != nil {
			return nil, err
		}
		if filters.Any() {
			for _, name := range builtinTagNames(reg) {
				ns, path, _ := strings.Cut(name, ":")
				if filters.Builtin(ns, "tags/"+dir+"/"+path+".json") {
					tag := raw[name]
					tag.Replace = true
					raw[name] = tag
				}
			}
		}
		if len(raw) == 0 {
			continue
		}
		tags := make(map[string]registry.PackTag, len(raw))
		for id, tag := range raw {
			entries := make([]registry.PackTagEntry, len(tag.Entries))
			for i, e := range tag.Entries {
				entries[i] = registry.PackTagEntry{ID: e.ID, Tag: e.Tag, Required: e.Required}
			}
			tags[id] = registry.PackTag{Replace: tag.Replace, Entries: entries}
		}
		out[reg] = tags
	}
	for _, reg := range unappliedTagRegistries {
		raw, err := datapack.LoadTags(dirs, strings.TrimPrefix(reg, "minecraft:"), skip)
		if err != nil {
			return nil, err
		}
		if len(raw) > 0 {
			slog.Warn("Ignoring data pack tags of a registry whose tags are not loadable", "registry", reg, "tags", len(raw))
		}
	}
	return out, nil
}

var unappliedTagRegistries = []string{"minecraft:game_event", "minecraft:potion", "minecraft:point_of_interest_type"}

func (s *Server) preparePackTags(tags registry.PackTags) *registry.TagLookup {
	if len(tags) == 0 && !s.packTagsApplied {
		return nil
	}
	lookup, problems := registry.BuildPackTags(tags)
	for _, problem := range problems {
		slog.Error("Couldn't load tag " + problem)
	}
	return lookup
}

func builtinTagNames(reg string) []string {
	var names []string
	for _, r := range registry.Tags {
		if r.Registry == reg {
			for _, t := range r.Tags {
				names = append(names, t.Name)
			}
		}
	}
	for _, r := range registry.BuiltinTags {
		if r.Registry == reg {
			for _, t := range r.Tags {
				names = append(names, t.Name)
			}
		}
	}
	return names
}
