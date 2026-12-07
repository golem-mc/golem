package world

import (
	"fmt"
	"strings"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type DimensionShape = dimensionShape

func (s DimensionShape) Type() string  { return s.typ }
func (s DimensionShape) MinY() int32   { return s.minY }
func (s DimensionShape) Height() int32 { return s.height }

var builtinShapes = map[string]dimensionShape{
	DimensionType:               dimensionShapes[DimensionName],
	"minecraft:overworld_caves": withCeiling(dimensionShapes[DimensionName]),
	NetherType:                  dimensionShapes[NetherName],
	EndType:                     dimensionShapes[EndName],
}

func withCeiling(s dimensionShape) dimensionShape {
	s.ceiling = true
	return s
}

func ShapeOfType(name string, data nbt.Tag) (DimensionShape, error) {
	builtin, isBuiltin := builtinShapes[name]
	if data == nil && isBuiltin {
		builtin.typ = name
		return builtin, nil
	}
	c, ok := nbt.CompoundView(data)
	if !ok {
		return DimensionShape{}, fmt.Errorf("dimension type %s has no data", name)
	}
	minY, okMin := nbt.IntValue(c["min_y"])
	height, okH := nbt.IntValue(c["height"])
	logical, okL := nbt.IntValue(c["logical_height"])
	if !okMin || !okH || !okL {
		return DimensionShape{}, fmt.Errorf("dimension type %s lacks min_y, height or logical_height", name)
	}
	if minY < worldMinY || height < sectionSize || minY > worldMinY+worldHeight-height ||
		minY%sectionSize != 0 || height%sectionSize != 0 {
		return DimensionShape{}, fmt.Errorf("dimension type %s spans y=%d..%d, outside the supported -64..320 in whole sections", name, minY, int64(minY)+int64(height))
	}
	if logical < 0 || logical > height {
		return DimensionShape{}, fmt.Errorf("dimension type %s has logical_height %d outside [0,%d]", name, logical, height)
	}
	skyLight := nbt.BoolField(c, "has_skylight")
	if isBuiltin {
		if _, ok := c["has_skylight"].(nbt.Byte); !ok {
			return DimensionShape{}, fmt.Errorf("dimension type %s lacks a boolean has_skylight", name)
		}
		if minY != builtin.minY || height != builtin.height || skyLight != builtin.skyLight {
			return DimensionShape{}, fmt.Errorf("dimension type %s changes the built-in chunk band or skylight layout", name)
		}
	}
	clock, _ := nbt.Get[nbt.String](c, "default_clock")
	var defaultClock string
	if clock != "" {
		defaultClock = registry.Qualify(string(clock))
	}
	ambientLight, _ := nbt.FloatField(c, "ambient_light")
	blockLightLimit, _ := nbt.IntField(c, "monster_spawn_block_light_limit")
	lightMin, lightMax := monsterSpawnLightOf(c["monster_spawn_light_level"])
	infiniburn := registry.TagIDInfiniburnOverworld
	if tag, ok := nbt.Get[nbt.String](c, "infiniburn"); ok {
		infiniburn = registry.BlockTagOf(strings.TrimPrefix(string(tag), "#"))
	}
	return DimensionShape{
		coordinateScale:        nbt.DoubleFieldOr(c, "coordinate_scale", 1),
		infiniburn:             infiniburn,
		minY:                   minY,
		height:                 height,
		logicalHeight:          logical,
		skyLight:               skyLight,
		ceiling:                nbt.BoolField(c, "has_ceiling"),
		fixedTime:              nbt.BoolField(c, "has_fixed_time"),
		dragonFight:            nbt.BoolField(c, "has_ender_dragon_fight"),
		typ:                    name,
		defaultClock:           defaultClock,
		ambientLight:           ambientLight,
		monsterBlockLightLimit: int(blockLightLimit),
		monsterLightMin:        lightMin,
		monsterLightMax:        lightMax,
	}, nil
}

func monsterSpawnLightOf(tag nbt.Tag) (minVal, maxVal int) {
	if tag == nil {
		return 0, 0
	}
	if v, ok := nbt.IntValue(tag); ok {
		return int(v), int(v)
	}
	c, ok := nbt.CompoundView(tag)
	if !ok {
		return 0, 0
	}
	kind, _ := nbt.Get[nbt.String](c, "type")
	switch registry.Qualify(string(kind)) {
	case "minecraft:constant":
		v, _ := nbt.IntField(c, "value")
		return int(v), int(v)
	case "minecraft:uniform":
		lo, _ := nbt.IntField(c, "min_inclusive")
		hi, _ := nbt.IntField(c, "max_inclusive")
		if hi < lo {
			hi = lo
		}
		return int(lo), int(hi)
	}
	return 0, 0
}

func StemGenerator(gen nbt.Compound, shape DimensionShape, seed int64, structures bool) (Generator, error) {
	kind, _ := nbt.Get[nbt.String](gen, "type")
	switch kind {
	case "minecraft:flat":
		settings, _ := nbt.Get[nbt.Compound](gen, "settings")
		flat, ok := flatSettingsOf(settings)
		if !ok {
			return nil, fmt.Errorf("flat generator settings are incomplete or name an unknown block")
		}
		if gap := shape.minY - worldMinY; gap > 0 {
			flat.layers = append([]flatLayer{{state: registry.BlockAir.DefaultState(), height: gap}}, flat.layers...)
		}
		flat.seed = seed
		return flat, nil
	case "minecraft:noise":
		settings, _ := nbt.Get[nbt.String](gen, "settings")
		src, _ := nbt.Get[nbt.Compound](gen, "biome_source")
		srcKind, _ := nbt.Get[nbt.String](src, "type")
		switch settings {
		case "minecraft:overworld", levelTypeLargeBiomes, levelTypeAmplified:
			g := &OverworldGenerator{preset: presetOf(string(settings))}
			switch srcKind {
			case "minecraft:fixed":
				name, _ := nbt.Get[nbt.String](src, "biome")
				biome, ok := overworldBiomeNamed(registry.Qualify(string(name)))
				if !ok {
					return nil, fmt.Errorf("biome %q is not an overworld biome", name)
				}
				g.single, g.hasSingle = biome, true
				g.terrain, g.preset = g.preset, presetSingleBiome
			case "minecraft:multi_noise":
				if preset, _ := nbt.Get[nbt.String](src, "preset"); preset != "minecraft:overworld" {
					return nil, fmt.Errorf("multi_noise preset %q is not supported", preset)
				}
			default:
				return nil, fmt.Errorf("biome source %q is not supported", srcKind)
			}
			g.setSeed(seed)
			return g, nil
		case "minecraft:nether", "minecraft:end":
			if !vanillaBiomeSource(gen, settings) {
				return nil, fmt.Errorf("noise settings %q with this biome_source are not supported", settings)
			}
			if settings == "minecraft:end" {
				return NewEndGenerator(seed), nil
			}
			g := NewNetherGenerator(seed)
			if !structures {
				g.DisableStructures()
			}
			return g, nil
		}
		return nil, fmt.Errorf("noise settings %q are not supported", settings)
	}
	return nil, fmt.Errorf("generator %q is not supported", kind)
}

func vanillaBiomeSource(gen nbt.Compound, settings nbt.String) bool {
	src, _ := nbt.Get[nbt.Compound](gen, "biome_source")
	kind, _ := nbt.Get[nbt.String](src, "type")
	preset, _ := nbt.Get[nbt.String](src, "preset")
	if settings == "minecraft:nether" {
		return kind == "minecraft:multi_noise" && preset == "minecraft:nether"
	}
	return kind == "minecraft:the_end"
}

func StemOverworld(gen nbt.Compound, shape DimensionShape, levelSeed string, structures bool) (Generator, error) {
	spec := strings.TrimSpace(levelSeed)
	var seed int64
	if spec != "" {
		seed = ParseSeed(spec)
	}
	g, err := StemGenerator(gen, shape, seed, structures)
	if err != nil {
		return nil, err
	}
	switch t := g.(type) {
	case *OverworldGenerator:
		t.deferred = spec == ""
		return t, nil
	case *FlatGenerator:
		return flatGenerator(t, spec), nil
	}
	return nil, fmt.Errorf("generator %T is not an overworld's", g)
}

func NewCustomDimensionWorld(dir, name string, shape DimensionShape, gen Generator) *World {
	w, _ := newWorld(dir, gen, name, shape, false)
	return w
}

func NewFolderDimensionWorld(dir, folder, folderDim, name string, shape DimensionShape, gen Generator) *World {
	w, _ := newWorldIn(dir, DimensionDir(folder, folderDim), gen, name, shape, false)
	return w
}

func ReadFolderMeta(folder string) (m PluginMeta, ok bool, err error) {
	level, err := LoadLevel(folder)
	if err != nil || !level.existed {
		return m, false, err
	}
	return PluginMeta{Seed: level.Seed, Spawn: level.Spawn}, level.HasSeed, nil
}

func FolderDimensionName(typeName string) string {
	switch typeName {
	case DimensionType, "minecraft:overworld_caves":
		return DimensionName
	case NetherType:
		return NetherName
	case EndType:
		return EndName
	}
	return typeName
}
