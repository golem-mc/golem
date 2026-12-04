package server

import (
	"errors"
	"strings"

	"github.com/golem-mc/golem/internal/server/datapack"
	"github.com/golem-mc/golem/registry"
)

func loadPackLoot(layers *registry.PackLayers, dirs []string, skip func(file string, err error), bad *packErrors) (map[string]registry.LootTable, map[string]registry.LootCondition, map[string]registry.LootFunction, error) {
	rawTables, err := datapack.LoadResources(dirs, "loot_table", skip)
	if err != nil {
		return nil, nil, nil, err
	}
	tables := make(map[string]registry.LootTable, len(rawTables))
	for id, raw := range rawTables {
		table, err := datapack.DecodeLootTable(layers, raw)
		if err != nil {
			if errors.Is(err, datapack.ErrWeightOverflow) {
				return nil, nil, nil, err
			}
			bad.add("loot_table", id, err)
			continue
		}
		tables[id] = table
	}
	rawPredicates, err := datapack.LoadResources(dirs, "predicate", skip)
	if err != nil {
		return nil, nil, nil, err
	}
	predicates := make(map[string]registry.LootCondition, len(rawPredicates))
	for id, raw := range rawPredicates {
		cond, err := datapack.DecodePredicate(layers, raw)
		if err != nil {
			if errors.Is(err, datapack.ErrWeightOverflow) {
				return nil, nil, nil, err
			}
			bad.add("predicate", id, err)
			continue
		}
		predicates[id] = cond
	}
	rawModifiers, err := datapack.LoadResources(dirs, "item_modifier", skip)
	if err != nil {
		return nil, nil, nil, err
	}
	modifiers := make(map[string]registry.LootFunction, len(rawModifiers))
	for id, raw := range rawModifiers {
		fn, err := datapack.DecodeItemModifier(layers, raw)
		if err != nil {
			if errors.Is(err, datapack.ErrWeightOverflow) {
				return nil, nil, nil, err
			}
			bad.add("item_modifier", id, err)
			continue
		}
		modifiers[id] = fn
	}
	return tables, predicates, modifiers, nil
}

func hiddenLoot(dirs []string, tables map[string]registry.LootTable) map[string]bool {
	filters := datapack.LoadFilters(dirs)
	if !filters.Any() {
		return nil
	}
	hidden := map[string]bool{}
	for _, name := range registry.BuiltinLootTableNames() {
		ns, path, _ := strings.Cut(name, ":")
		if _, packed := tables[name]; packed || !filters.Builtin(ns, "loot_table/"+path+".json") {
			continue
		}
		hidden[name] = true
	}
	return hidden
}

func (s *Server) applyPackLoot(tables map[string]registry.LootTable, predicates map[string]registry.LootCondition, modifiers map[string]registry.LootFunction, hidden map[string]bool) {
	layered := len(tables) > 0 || len(predicates) > 0 || len(modifiers) > 0 || len(hidden) > 0
	if !layered && !s.packLootApplied {
		return
	}
	s.packLootApplied = layered
	registry.ApplyPackLootHiding(tables, predicates, modifiers, hidden)
}

// another resolves it whatever the files' order, so a pass repeats while it
func loadPackSlotSources(layers *registry.PackLayers, dirs []string, skip func(file string, err error), bad *packErrors) error {
	raws, err := datapack.LoadResources(dirs, "slot_source", skip)
	if err != nil {
		return err
	}
	sources := make(map[string]registry.SlotSource, len(raws))
	layers.SetSlotSources(sources)
	for progress := true; progress && len(sources) < len(raws); {
		progress = false
		for id, raw := range raws {
			if _, done := sources[id]; done {
				continue
			}
			if source, err := datapack.DecodeSlotSource(layers, raw); err == nil {
				sources[id] = source
				progress = true
			}
		}
	}
	for id, raw := range raws {
		if _, done := sources[id]; !done {
			_, err := datapack.DecodeSlotSource(layers, raw)
			bad.add("slot_source", id, err)
		}
	}
	return nil
}
