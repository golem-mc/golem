package rules

import (
	"math"
	"slices"

	"github.com/golem-mc/golem/registry"
)

type sheepPalette struct {
	common string
	others [4]string
}

type IntDice interface {
	NextIntN(n int32) int32
}

func SheepSpawnColour(biome registry.Biome, rng IntDice) string {
	var palette sheepPalette
	switch {
	case biome.InTag(registry.BiomeTagIDSpawnsWarmVariantFarmAnimals):
		palette = sheepPalette{common: "brown", others: [4]string{"gray", "light_gray", "white", "black"}}
	case biome.InTag(registry.BiomeTagIDSpawnsColdVariantFarmAnimals):
		palette = sheepPalette{common: "black", others: [4]string{"light_gray", "gray", "white", "brown"}}
	default:
		palette = sheepPalette{common: "white", others: [4]string{"black", "gray", "light_gray", "brown"}}
	}
	roll := rng.NextIntN(100)
	for i, weight := range [4]int32{5, 5, 5, 3} {
		if roll < weight {
			return palette.others[i]
		}
		roll -= weight
	}
	if rng.NextIntN(500) < 499 {
		return palette.common
	}
	return "pink"
}

type SpawnContext struct {
	Biome          registry.Biome
	MoonBrightness float32

	InStructure func(structureID string) bool
}

func SelectVariantToSpawn(registryName string, ctx SpawnContext, rng IntDice) (string, bool) {
	entries := registry.VariantSpawns(registryName)
	var matched []string
	best := math.MinInt
	for _, entry := range entries {
		for _, sel := range entry.Selectors {
			if sel.Priority < best {
				continue
			}
			if !matchesSpawnCondition(sel, ctx) {
				continue
			}
			if sel.Priority > best {
				best = sel.Priority
				matched = matched[:0]
			}
			matched = append(matched, entry.Name)
		}
	}
	if len(matched) == 0 {
		return "", false
	}
	return matched[rng.NextIntN(int32(len(matched)))], true
}

func matchesSpawnCondition(sel registry.VariantSpawnSelector, ctx SpawnContext) bool {
	switch sel.Kind {
	case registry.SpawnConditionAlways:
		return true
	case registry.SpawnConditionBiome:
		return sel.MatchesBiome(ctx.Biome)
	case registry.SpawnConditionMoonBrightness:
		moon := float64(ctx.MoonBrightness)
		if sel.HasMinMoon && moon < sel.MinMoon {
			return false
		}
		if sel.HasMaxMoon && moon > sel.MaxMoon {
			return false
		}
		return true
	case registry.SpawnConditionStructure:
		if ctx.InStructure == nil {
			return false
		}
		if sel.StructureTag != "" {
			members, ok := registry.StructureTagMembers(sel.StructureTag)
			if !ok {
				return false
			}
			return slices.ContainsFunc(members, ctx.InStructure)
		}
		return slices.ContainsFunc(sel.Structures, ctx.InStructure)
	default:
		return false
	}
}

func RandomRegistryEntry(name string, rng IntDice) string {
	r, ok := registry.Get(name)
	if !ok || len(r.Entries) == 0 {
		return ""
	}
	return r.Entries[rng.NextIntN(int32(len(r.Entries)))]
}
