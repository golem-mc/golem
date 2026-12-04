package registry

import (
	"maps"
	"slices"
	"sync/atomic"

	"github.com/golem-mc/golem/nbt"
)

var synchronizedNow = func() *atomic.Pointer[[]Registry] {
	p := new(atomic.Pointer[[]Registry])
	p.Store(&Synchronized)
	return p
}()

// Current returns the synchronized registries as Registry Data sends them: the built-in entries in their order, then the data packs' new ones.
func Current() []Registry { return *synchronizedNow.Load() }

// ApplyPackRegistries makes the data packs' entries of the synchronized registries, by registry name then entry name, what Get and Registry Data see.
func ApplyPackRegistries(packs map[string]map[string]nbt.Tag) []string {
	var problems []string
	out := make([]Registry, len(Synchronized))
	for i, r := range Synchronized {
		out[i] = r
		entries := packs[r.Name]
		if len(entries) == 0 {
			continue
		}
		data := make(map[string]nbt.Tag, len(entries))
		var added []string
		for _, name := range slices.Sorted(maps.Keys(entries)) {
			builtin := r.ID(name) >= 0
			switch {
			case !builtin && r.Name == "minecraft:worldgen/biome":
				problems = append(problems, "new biome "+name+" is not loaded: world generation cannot place it")
				continue
			case !builtin:
				added = append(added, name)
			}
			data[name] = entries[name]
		}
		if len(data) == 0 {
			continue
		}
		out[i].Entries = append(slices.Clip(r.Entries), added...)
		out[i].Data = data
	}
	synchronizedNow.Store(&out)
	if len(packs) == 0 {
		packBiomeClimates.Store(nil)
		packEnvBiomeFloats.Store(nil)
	}
	damageTypesNow.Store(newDamageTypeState())
	reindexEnchantments()
	reindexVariantSpawns()
	reindexSoundVariants()
	return problems
}
