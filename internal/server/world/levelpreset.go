package world

import (
	"log/slog"
	"strings"

	"github.com/golem-mc/golem/internal/server/world/terrain"
)

type overworldPreset uint8

const (
	presetNormal overworldPreset = iota
	presetLargeBiomes
	presetAmplified
	presetSingleBiome
	presetCaves
	presetFloatingIslands
)

const (
	levelTypeNormal       = "minecraft:normal"
	levelTypeFlat         = "minecraft:flat"
	levelTypeLargeBiomes  = "minecraft:large_biomes"
	levelTypeAmplified    = "minecraft:amplified"
	levelTypeSingleBiome  = "minecraft:single_biome_surface"
	noiseSettingsCaves    = "minecraft:caves"
	noiseSettingsFloating = "minecraft:floating_islands"
)

func parseLevelType(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	id := value
	if !strings.Contains(id, ":") {
		id = "minecraft:" + id
	}
	switch id {
	case levelTypeNormal, levelTypeFlat, levelTypeLargeBiomes, levelTypeAmplified, levelTypeSingleBiome, levelTypeDebug:
		return id
	}
	slog.Warn("Failed to parse level-type " + value + ", defaulting to " + levelTypeNormal)
	return levelTypeNormal
}

func presetOf(name string) overworldPreset {
	switch name {
	case levelTypeLargeBiomes:
		return presetLargeBiomes
	case levelTypeAmplified:
		return presetAmplified
	case levelTypeSingleBiome:
		return presetSingleBiome
	case noiseSettingsCaves:
		return presetCaves
	case noiseSettingsFloating:
		return presetFloatingIslands
	}
	return presetNormal
}

func (p overworldPreset) settings() string {
	switch p {
	case presetLargeBiomes:
		return levelTypeLargeBiomes
	case presetAmplified:
		return levelTypeAmplified
	case presetCaves:
		return noiseSettingsCaves
	case presetFloatingIslands:
		return noiseSettingsFloating
	}
	return "minecraft:overworld"
}

func (p overworldPreset) dimension() terrain.Dimension {
	switch p {
	case presetLargeBiomes:
		return terrain.OverworldLarge
	case presetAmplified:
		return terrain.OverworldAmplified
	case presetCaves:
		return terrain.Caves
	case presetFloatingIslands:
		return terrain.FloatingIslands
	}
	return terrain.Overworld
}

func (g *OverworldGenerator) terrainPreset() overworldPreset {
	if g.preset == presetSingleBiome {
		return g.terrain
	}
	return g.preset
}
