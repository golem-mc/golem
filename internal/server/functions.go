package server

import (
	"log/slog"
	"slices"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/datapack"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func (s *Server) loadFunctions(dirs []string) error {
	loaded, err := s.publishPacks(dirs)
	if err != nil {
		return err
	}
	s.funcs.Store(loaded)
	s.loadPending.Store(true)
	return nil
}

func (s *Server) publishPacks(dirs []string) (*loadedFunctions, error) {
	skip := func(file string, err error) {
		slog.Warn("Skipping data pack file " + file + ": " + err.Error())
	}
	layers := registry.StagePackLayers()
	var bad packErrors
	packTags, err := loadPackTags(dirs, skip)
	if err != nil {
		return nil, err
	}
	if lookup := s.preparePackTags(packTags); lookup != nil {
		layers.SetTags(lookup)
	}
	ints, floats, err := loadPackContextProviders(dirs, skip)
	if err != nil {
		return nil, err
	}
	layers.SetContextProviders(ints, floats)
	if err := datapack.ValidatePackContextProviders(layers, ints, floats); err != nil {
		return nil, err
	}
	if err := loadPackSlotSources(layers, dirs, skip, &bad); err != nil {
		return nil, err
	}
	packAdvancements, hiddenAdvancements, err := loadPackAdvancements(layers, dirs, skip, &bad)
	if err != nil {
		return nil, err
	}
	tables, predicates, modifiers, err := loadPackLoot(layers, dirs, skip, &bad)
	if err != nil {
		return nil, err
	}
	recipes, err := loadPackRecipes(dirs, datapack.NewResourceDecoder(layers), skip, &bad)
	if err != nil {
		return nil, err
	}
	if err := bad.err(); err != nil {
		return nil, err
	}
	layers.SetPredicates(predicates)
	files, err := datapack.LoadFunctions(dirs, skip)
	if err != nil {
		return nil, err
	}
	fns := command.CompileFunctions(files, s.Config.FunctionPermissionLevel, layers, func(id string, err error) {
		slog.Error("Failed to load function " + id + ": " + err.Error())
	})
	tags, err := datapack.LoadFunctionTags(dirs, skip)
	if err != nil {
		return nil, err
	}
	fns.LoadTags(tags, func(id string, err error) {
		slog.Error("Couldn't load tag " + id + " as it is missing following references: " + err.Error())
	})
	hiddenTables := hiddenLoot(dirs, tables)
	layers.Publish()
	s.packTagsApplied = len(packTags) > 0
	s.templateFiles.SetPacks(dirs)
	s.structures.Clear()
	s.applyPackAdvancements(packAdvancements, hiddenAdvancements)
	s.applyPackLoot(tables, predicates, modifiers, hiddenTables)
	s.applyPackRecipes(recipes)
	for _, dim := range s.allDims() {
		for _, be := range dim.w.TickingBlockEntities() {
			be.Wake()
		}
	}
	return &loadedFunctions{lib: fns, tick: fns.Tag("minecraft:tick")}, nil
}

type loadedFunctions struct {
	lib  *command.Functions
	tick []*command.Function
}

func (s *Server) openRepository(enabled, disabled []string, skip func(file string, err error)) (*datapack.Repository, error) {
	if s.Config.SafeMode {
		slog.Warn("Safe mode active, only vanilla datapack will be loaded")
		return datapack.OpenOnly(s.levelDir, []string{"vanilla"}, skip)
	}
	return datapack.Open(s.levelDir, enabled, disabled, skip)
}

func (s *Server) openDataPacks() error {
	enabled, disabled, ok := s.world.DataPacks()
	if !s.world.Existed() || !ok {
		enabled, disabled = splitPackList(s.Config.InitialEnabledPacks), splitPackList(s.Config.InitialDisabledPacks)
	}
	skip := func(file string, err error) {
		slog.Warn("Skipping data pack file " + file + ": " + err.Error())
	}
	repo, err := s.openRepository(enabled, disabled, skip)
	if err != nil {
		return err
	}
	s.packs = &serverPacks{Repository: repo, srv: s}
	enabled, disabled = repo.Config()
	if s.Config.SafeMode {
		disabled = nil
	}
	s.world.SetDataPacks(enabled, disabled)
	if err := loadPackRegistries(s.packs.Dirs(), skip); err != nil {
		return err
	}
	if err := loadPackJigsaw(s.templateFiles.WorldDir, s.packs.Dirs(), skip); err != nil {
		return err
	}
	if err := loadPackTrades(s.packs.Dirs(), skip); err != nil {
		return err
	}
	if s.packStems, err = loadPackStems(s.packs.Dirs()); err != nil {
		return err
	}
	return s.loadFunctions(s.packs.Dirs())
}

func splitPackList(list string) []string {
	var out []string
	for id := range strings.SplitSeq(list, ",") {
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	return out
}

type serverPacks struct {
	*datapack.Repository
	srv *Server
}

func (p *serverPacks) Edit(change func() (ids []string, ok bool)) error {
	p.srv.packReloadMu.Lock()
	defer p.srv.packReloadMu.Unlock()
	ids, ok := change()
	if !ok {
		return nil
	}
	return p.selectLocked(ids)
}

func (p *serverPacks) selectLocked(ids []string) error {
	if err := p.srv.loadFunctions(p.DirsOf(ids)); err != nil {
		return err
	}
	p.SetSelected(ids)
	p.srv.world.SetDataPacks(p.Config())
	p.srv.resendResources()
	return nil
}

func (p *serverPacks) ReloadAll() error {
	p.srv.packReloadMu.Lock()
	defer p.srv.packReloadMu.Unlock()
	if err := p.Reload(); err != nil {
		return err
	}
	_, disabled, _ := p.srv.world.DataPacks()
	selected := p.SelectedIDs()
	for _, pk := range p.Available() {
		if pk.Source == datapack.SourceWorld && !slices.Contains(disabled, pk.ID) && !slices.Contains(selected, pk.ID) {
			selected = append(selected, pk.ID)
		}
	}
	return p.selectLocked(selected)
}

func (s *Server) resendResources() {
	tags, err := tagsPayload()
	if err != nil {
		slog.Error("Failed to build the tags: " + err.Error())
		return
	}
	s.broadcast(protocol.IDPlayUpdateTags, tags)
	recipes := updateRecipesPayload()
	s.mu.RLock()
	players := s.clientsLocked()
	s.mu.RUnlock()
	for _, c := range players {
		c.send(protocol.IDPlayUpdateRecipes, recipes)
		c.send(protocol.IDPlayRecipeBookSettings, recipeBookSettingsPayload(c.recipeBookState()))
		c.send(protocol.IDPlayRecipeBookAdd, c.recipeBookAddPayload())
	}
}

func (s *Server) runScheduled(cb world.TimerCallback) {
	lib := s.funcs.Load().lib
	fns := lib.Tag(cb.ID)
	if !cb.Tag {
		fn, ok := lib.Get(cb.ID)
		if !ok {
			return
		}
		fns = []*command.Function{fn}
	}
	s.runTag(fns)
}

func (s *Server) tickFunctions() {
	pending := s.loadPending.Swap(false)
	funcs := s.funcs.Load()
	if pending {
		s.runTag(funcs.lib.Tag("minecraft:load"))
	}
	s.runTag(funcs.tick)
}

func (s *Server) runTag(fns []*command.Function) {
	for _, fn := range fns {
		command.RunFunction(s.gameLoopSource(), fn)
	}
}
