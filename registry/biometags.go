package registry

import (
	"maps"
	"slices"
)

// BiomeTagID indexes a biome tag, with built-in IDs stable across reloads.
type BiomeTagID uint16

const noBiomeTag BiomeTagID = unknownTag

var baseBiomeTagNames = slices.Sorted(maps.Keys(syncTagsByName(Tags, "minecraft:worldgen/biome")))

// BiomeTagLookup is an immutable snapshot of biome tag membership.
type BiomeTagLookup = tagTable[BiomeTagID, Biome]

// BiomeTagOf returns the ID of a biome tag or an ID with no members for an unknown name.
func BiomeTagOf(tag string) BiomeTagID { return tagsNow.Load().biomeTable.id(tag) }

// InTag reports whether the biome belongs to the tag.
func (b Biome) InTag(tag BiomeTagID) bool { return tagsNow.Load().biomeTable.InTag(b, tag) }

// BiomeInTag reports whether a named biome belongs to a named tag.
func BiomeInTag(biome, tag string) bool {
	b, ok := BiomeByName(biome)
	t := &tagsNow.Load().biomeTable
	return ok && t.InTag(b, t.id(tag))
}

// BiomeTagExists reports whether a data pack defines the biome tag.
func BiomeTagExists(tag string) bool { return tagsNow.Load().biomeTable.hasTag(tag) }
