package world

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/golem-mc/golem/internal/server/world/terrain"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const worldGenFile = "data/minecraft/world_gen_settings.dat"

func readWorldGen(dir string) (int64, error) {
	data, err := readSavedData(dir, worldGenFile)
	if err != nil {
		return 0, err
	}
	s, ok := nbt.Get[nbt.Long](data, "seed")
	if !ok {
		return 0, fmt.Errorf("%s has no seed", worldGenFile)
	}
	return int64(s), nil
}

func overworldGenerator(settings nbt.Compound) (nbt.Compound, bool) {
	dims, _ := nbt.Get[nbt.Compound](settings, "dimensions")
	overworld, _ := nbt.Get[nbt.Compound](dims, DimensionName)
	return nbt.Get[nbt.Compound](overworld, "generator")
}

type generatorConfig struct {
	levelType  string
	fixedBiome string
	flat       *FlatGenerator
}

func storedGenerator(dir string) generatorConfig {
	data, version, err := readSavedDataVersion(dir, worldGenFile, MaxSavedData, false)
	if err == nil {
		gen, _ := overworldGenerator(data)
		return savedGeneratorConfig(gen, version)
	}
	if !errors.Is(err, errNoSavedData) {
		slog.Warn("could not read the world's generator settings", "error", err)
	}
	level, err := LoadLevel(dir)
	if err != nil || !level.existed {
		return generatorConfig{}
	}
	if settings, ok := nbt.Get[nbt.Compound](level.raw, "WorldGenSettings"); ok {
		if gen, ok := overworldGenerator(settings); ok {
			version, _ := nbt.IntField(level.raw, "DataVersion")
			cfg := savedGeneratorConfig(gen, version)
			if cfg.flat != nil && flatBelowOldGround(level.raw, settings) {
				cfg.flat.raiseToOldGround()
			}
			return cfg
		}
	}
	if g, ok := nbt.Get[nbt.Int](level.raw, "Generator"); ok {
		if g == generatorFlat {
			return generatorConfig{levelType: levelTypeFlat, flat: NewFlatGenerator()}
		}
		return generatorConfig{levelType: levelTypeNormal}
	}
	if name, ok := nbt.Get[nbt.String](level.raw, "generatorName"); ok {
		return legacyGenerator(strings.ToLower(string(name)), level.raw)
	}
	return generatorConfig{}
}

func legacyGenerator(name string, level nbt.Compound) generatorConfig {
	switch name {
	case "flat":
		options, _ := nbt.Get[nbt.Compound](level, "generatorOptions")
		layers, ok := nbt.Get[nbt.List](options, "layers")
		if !ok {
			layers = nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
				nbt.Compound{"block": nbt.String("minecraft:bedrock"), "height": nbt.Int(1)},
				nbt.Compound{"block": nbt.String("minecraft:dirt"), "height": nbt.Int(2)},
				nbt.Compound{"block": nbt.String("minecraft:grass_block"), "height": nbt.Int(1)},
			}}
		}
		biome, ok := nbt.Get[nbt.String](options, "biome")
		if !ok {
			biome = "minecraft:plains"
		}
		flat, _ := flatSettingsOf(nbt.Compound{"layers": layers, "biome": biome})
		if flat != nil {
			flat.raiseToOldGround()
		}
		return generatorConfig{levelType: levelTypeFlat, flat: flat}
	case "amplified":
		return generatorConfig{levelType: levelTypeAmplified}
	case "largebiomes":
		return generatorConfig{levelType: levelTypeLargeBiomes}
	case "debug_all_block_states":
		return generatorConfig{levelType: levelTypeDebug}
	case "buffet":
		return buffetGenerator(level)
	}
	return generatorConfig{levelType: levelTypeNormal}
}

func buffetGenerator(level nbt.Compound) generatorConfig {
	options, _ := nbt.Get[nbt.Compound](level, "generatorOptions")
	if raw, ok := nbt.Get[nbt.String](level, "generatorOptions"); ok {
		var value map[string]any
		if err := json.Unmarshal([]byte(raw), &value); err == nil {
			options = jsonToNBT(value).(nbt.Compound)
		}
	}
	cfg := generatorConfig{levelType: levelTypeNormal}
	chunks, _ := nbt.Get[nbt.Compound](options, "chunk_generator")
	if kind, _ := nbt.Get[nbt.String](chunks, "type"); kind == "minecraft:caves" || kind == "minecraft:floating_islands" {
		cfg.levelType = string(kind)
	}
	source, ok := nbt.Get[nbt.Compound](options, "biome_source")
	if kind, _ := nbt.Get[nbt.String](source, "type"); ok && kind != "minecraft:fixed" {
		return cfg
	}
	biome := nbt.String("minecraft:ocean")
	opts, _ := nbt.Get[nbt.Compound](source, "options")
	if biomes, _ := nbt.Get[nbt.List](opts, "biomes"); len(biomes.Items) > 0 {
		if first, ok := biomes.Items[0].(nbt.String); ok {
			biome = first
		}
	}
	version, _ := nbt.IntField(level, "DataVersion")
	cfg.fixedBiome = RenameOldBiome(string(biome), version)
	return cfg
}

func flatBelowOldGround(level, settings nbt.Compound) bool {
	v, _ := nbt.IntField(level, "DataVersion")
	if v == 0 || v >= 2832 {
		return false
	}
	if _, ok := settings["has_increased_height_already"]; ok {
		return !nbt.BoolField(settings, "has_increased_height_already")
	}
	return v < 2693 || v >= 2707 && v < 2825
}

func (g *FlatGenerator) raiseToOldGround() {
	air := flatLayer{state: registry.BlockAir.DefaultState(), height: 64}
	g.layers = append([]flatLayer{air}, g.layers...)
}

func savedGeneratorConfig(gen nbt.Compound, version int32) generatorConfig {
	kind, _ := nbt.Get[nbt.String](gen, "type")
	switch registry.Qualify(string(kind)) {
	case levelTypeFlat:
		settings, _ := nbt.Get[nbt.Compound](gen, "settings")
		flat, _ := flatSettingsOf(settings)
		return generatorConfig{levelType: levelTypeFlat, flat: flat}
	case debugGeneratorType:
		return generatorConfig{levelType: levelTypeDebug}
	}
	cfg := generatorConfig{levelType: levelTypeNormal}
	name, _ := nbt.Get[nbt.String](gen, "settings")
	switch settings := registry.Qualify(string(name)); settings {
	case levelTypeLargeBiomes, levelTypeAmplified, "minecraft:caves", "minecraft:floating_islands":
		cfg.levelType = settings
	}
	source, _ := nbt.Get[nbt.Compound](gen, "biome_source")
	if kind, _ := nbt.Get[nbt.String](source, "type"); registry.Qualify(string(kind)) == "minecraft:fixed" {
		biome, _ := nbt.Get[nbt.String](source, "biome")
		cfg.fixedBiome = RenameOldBiome(string(biome), version)
	}
	return cfg
}

func flatSettingsOf(preset nbt.Compound) (*FlatGenerator, bool) {
	biome, _ := nbt.Get[nbt.String](preset, "biome")
	raw, ok := nbt.Get[nbt.List](preset, "layers")
	if !ok {
		return nil, false
	}
	var layers []flatLayer
	for _, item := range raw.Items {
		layer, ok := item.(nbt.Compound)
		if !ok {
			return nil, false
		}
		block, ok := nbt.Get[nbt.String](layer, "block")
		height, okH := nbt.IntValue(layer["height"])
		if !ok || !okH {
			return nil, false
		}
		l, err := flatLayerOf(string(block), int(height))
		if err != nil {
			return nil, false
		}
		if l.height > 0 {
			layers = append(layers, l)
		}
	}
	g := newFlatGenerator(flatBiome(withNamespace(string(biome))), layers)
	g.features, g.lakes = nbt.BoolField(preset, "features"), nbt.BoolField(preset, "lakes")
	var ids []string
	present := true
	switch v := preset["structure_overrides"].(type) {
	case nbt.String:
		ids = []string{string(v)}
	case nbt.List:
		for _, item := range v.Items {
			id, ok := item.(nbt.String)
			if !ok {
				present = false
				break
			}
			ids = append(ids, string(id))
		}
	default:
		present = false
	}
	g.setStructureSets(ids, present)
	return g, true
}

func overworldNoiseGenerator(preset overworldPreset, biome terrain.OverworldBiome, noise overworldPreset) nbt.Compound {
	if preset != presetSingleBiome {
		return noiseGenerator("minecraft:overworld", preset.settings())
	}
	gen := noiseGenerator("minecraft:overworld", noise.settings())
	gen["biome_source"] = nbt.Compound{"type": nbt.String("minecraft:fixed"), "biome": nbt.String("minecraft:" + biome.Name())}
	return gen
}

func flatWorldGenSettings(seed int64, g *FlatGenerator, structures bool) nbt.Compound {
	return worldGenSettingsFor(seed, flatGeneratorSettings(g), structures)
}

func noiseGenerator(preset, settings string) nbt.Compound {
	return nbt.Compound{
		"type": nbt.String("minecraft:noise"),
		"biome_source": nbt.Compound{
			"type":   nbt.String("minecraft:multi_noise"),
			"preset": nbt.String(preset),
		},
		"settings": nbt.String(settings),
	}
}

func worldGenSettingsFor(seed int64, overworld nbt.Compound, structures bool) nbt.Compound {
	return nbt.Compound{
		"seed":                nbt.Long(seed),
		"generate_structures": nbt.Byte(boolByte(structures)),
		"bonus_chest":         nbt.Byte(0),
		"dimensions": nbt.Compound{
			DimensionName: nbt.Compound{
				"type":      nbt.String(DimensionType),
				"generator": overworld,
			},
			NetherName: nbt.Compound{
				"type":      nbt.String(NetherType),
				"generator": noiseGenerator("minecraft:nether", "minecraft:nether"),
			},
			EndName: nbt.Compound{
				"type": nbt.String(EndType),
				"generator": nbt.Compound{
					"type":         nbt.String("minecraft:noise"),
					"biome_source": nbt.Compound{"type": nbt.String("minecraft:the_end")},
					"settings":     nbt.String("minecraft:end"),
				},
			},
		},
	}
}

func flatGeneratorSettings(g *FlatGenerator) nbt.Compound {
	layers := make([]nbt.Tag, 0, len(g.layers))
	for _, l := range g.layers {
		name, _, ok := registry.BlockStateName(l.state)
		if !ok {
			panic("flat generator layer carries a block state the registry does not know")
		}
		layers = append(layers, nbt.Compound{
			"block":  nbt.String(name),
			"height": nbt.Int(l.height),
		})
	}
	settings := nbt.Compound{
		"biome":    nbt.String(g.biomeName),
		"features": nbt.Byte(boolByte(g.features)),
		"lakes":    nbt.Byte(boolByte(g.lakes)),
		"layers":   nbt.List{Elem: nbt.TypeCompound, Items: layers},
	}
	if !g.allStructureSets {
		sets := make([]nbt.Tag, len(g.structureSets))
		for i, id := range g.structureSets {
			sets[i] = nbt.String(id)
		}
		settings["structure_overrides"] = nbt.List{Elem: nbt.TypeString, Items: sets}
	}
	return nbt.Compound{"type": nbt.String("minecraft:flat"), "settings": settings}
}

func boolByte(b bool) int8 {
	if b {
		return 1
	}
	return 0
}

func (w *World) ensureWorldGen() error {
	if _, err := os.Stat(filepath.Join(w.dir, worldGenFile)); err == nil {
		return nil
	}
	w.timeMu.Lock()
	seed := w.level.Seed
	settings, _ := nbt.Get[nbt.Compound](w.level.raw, "WorldGenSettings")
	_, hasDimensions := nbt.Get[nbt.Compound](settings, "dimensions")
	older := w.level.olderVersion()
	w.timeMu.Unlock()
	if older || hasDimensions {
		return nil
	}
	var out nbt.Compound
	g, _ := w.gen.(*OverworldGenerator)
	flat, _ := w.gen.(*FlatGenerator)
	_, debug := w.gen.(*DebugGenerator)
	switch {
	case debug:
		out = worldGenSettingsFor(seed, nbt.Compound{"type": nbt.String(debugGeneratorType)}, true)
	case flat != nil:
		out = flatWorldGenSettings(seed, flat, false)
		out["bonus_chest"] = nbt.Byte(boolByte(flat.bonusChest))
	case g != nil && g.flat != nil:
		out = flatWorldGenSettings(seed, g.flat, !g.noStructures)
	default:
		gen := overworldNoiseGenerator(presetNormal, terrain.OverworldPlains, presetNormal)
		if g != nil {
			gen = overworldNoiseGenerator(g.preset, g.singleBiome(), g.terrain)
		}
		out = worldGenSettingsFor(seed, gen, true)
		if g != nil && g.noStructures {
			out["generate_structures"] = nbt.Byte(0)
		}
	}
	if g != nil {
		out["bonus_chest"] = nbt.Byte(boolByte(g.bonusChest))
	}
	return writeSavedData(w.dir, worldGenFile, out)
}
