package world

import (
	"fmt"
	"strings"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/internal/server/world/terrain"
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
		settingsID := registry.Qualify(string(settings))
		src, _ := nbt.Get[nbt.Compound](gen, "biome_source")
		srcKind, _ := nbt.Get[nbt.String](src, "type")
		switch settingsID {
		case "minecraft:overworld", levelTypeLargeBiomes, levelTypeAmplified, noiseSettingsCaves, noiseSettingsFloating:
			g := &OverworldGenerator{preset: presetOf(settingsID)}
			if err := applyOverworldBiomeSource(g, src, registry.Qualify(string(srcKind))); err != nil {
				return nil, err
			}
			if !structures {
				g.DisableStructures()
			}
			g.setSeed(seed)
			return g, nil
		case "minecraft:nether", "minecraft:end":
			if !vanillaBiomeSource(gen, nbt.String(settingsID)) {
				return nil, fmt.Errorf("noise settings %q with this biome_source are not supported", settings)
			}
			if settingsID == "minecraft:end" {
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

func applyOverworldBiomeSource(g *OverworldGenerator, src nbt.Compound, srcKind string) error {
	switch srcKind {
	case "minecraft:fixed":
		name, _ := nbt.Get[nbt.String](src, "biome")
		if !g.setFixedBiome(registry.Qualify(string(name))) {
			return fmt.Errorf("biome %q is not an overworld biome", name)
		}
		return nil
	case "minecraft:checkerboard":
		biomes, err := parseOverworldBiomeList(src["biomes"])
		if err != nil {
			return err
		}
		scale := int32(2)
		if raw, ok := src["scale"]; ok {
			v, ok := nbt.IntValue(raw)
			if !ok || v < 0 || v > 62 {
				return fmt.Errorf("checkerboard scale %v is outside 0..62", raw)
			}
			scale = v
		}
		g.setCheckerboardBiomes(biomes, int(scale))
		return nil
	case "minecraft:multi_noise":
		if presetTag, hasPreset := src["preset"]; hasPreset {
			preset, ok := presetTag.(nbt.String)
			if !ok || registry.Qualify(string(preset)) != "minecraft:overworld" {
				return fmt.Errorf("multi_noise preset %q is not supported", preset)
			}
			return nil
		}
		points, err := parseMultiNoiseBiomes(src["biomes"])
		if err != nil {
			return err
		}
		g.setMultiNoiseBiomes(points)
		return nil
	default:
		return fmt.Errorf("biome source %q is not supported", srcKind)
	}
}

func parseOverworldBiomeList(tag nbt.Tag) ([]terrain.OverworldBiome, error) {
	switch v := tag.(type) {
	case nbt.String:
		s := string(v)
		if rest, ok := strings.CutPrefix(s, "#"); ok {
			tagName := registry.Qualify(rest)
			if !registry.BiomeTagExists(tagName) {
				return nil, fmt.Errorf("unknown biome tag %q", s)
			}
			tagID := registry.BiomeTagOf(tagName)
			var out []terrain.OverworldBiome
			for b := range registry.Biome(registry.BiomeCount) {
				if !b.InTag(tagID) {
					continue
				}
				ob, ok := overworldBiomeNamed(b.Name())
				if !ok {
					return nil, fmt.Errorf("biome %q in tag %q is not an overworld biome", b.Name(), s)
				}
				out = append(out, ob)
			}
			if len(out) == 0 {
				return nil, fmt.Errorf("biome tag %q is empty", s)
			}
			return out, nil
		}
		ob, ok := overworldBiomeNamed(registry.Qualify(s))
		if !ok {
			return nil, fmt.Errorf("biome %q is not an overworld biome", s)
		}
		return []terrain.OverworldBiome{ob}, nil
	case nbt.List:
		if len(v.Items) == 0 {
			return nil, fmt.Errorf("checkerboard biomes list is empty")
		}
		out := make([]terrain.OverworldBiome, len(v.Items))
		for i, item := range v.Items {
			name, ok := item.(nbt.String)
			if !ok {
				return nil, fmt.Errorf("checkerboard biome entry %d is not a string", i)
			}
			ob, ok := overworldBiomeNamed(registry.Qualify(string(name)))
			if !ok {
				return nil, fmt.Errorf("biome %q is not an overworld biome", name)
			}
			out[i] = ob
		}
		return out, nil
	default:
		return nil, fmt.Errorf("checkerboard biomes is neither a tag, a biome nor a list")
	}
}

var climateParamKeys = [6]string{"temperature", "humidity", "continentalness", "erosion", "depth", "weirdness"}

func parseMultiNoiseBiomes(tag nbt.Tag) ([]levelgen.ClimatePoint, error) {
	list, ok := tag.(nbt.List)
	if !ok || len(list.Items) == 0 {
		return nil, fmt.Errorf("multi_noise biomes must be a non-empty list")
	}
	points := make([]levelgen.ClimatePoint, len(list.Items))
	for i, item := range list.Items {
		entry, ok := nbt.CompoundView(item)
		if !ok {
			return nil, fmt.Errorf("multi_noise biome entry %d is not a compound", i)
		}
		name, ok := nbt.Get[nbt.String](entry, "biome")
		if !ok {
			return nil, fmt.Errorf("multi_noise biome entry %d lacks biome", i)
		}
		ob, ok := overworldBiomeNamed(registry.Qualify(string(name)))
		if !ok {
			return nil, fmt.Errorf("biome %q is not an overworld biome", name)
		}
		params, ok := nbt.Get[nbt.Compound](entry, "parameters")
		if !ok {
			return nil, fmt.Errorf("multi_noise biome entry %d lacks parameters", i)
		}
		var bounds [7][2]int64
		for axis, key := range climateParamKeys {
			lo, hi, err := parseClimateParam(params[key])
			if err != nil {
				return nil, fmt.Errorf("multi_noise entry %d %s: %w", i, key, err)
			}
			bounds[axis] = [2]int64{lo, hi}
		}
		off, ok := nbt.FloatField(params, "offset")
		if !ok || off < 0 || off > 1 {
			return nil, fmt.Errorf("multi_noise entry %d offset is missing or outside 0..1", i)
		}
		qOff := int64(float32(off * 10000))
		bounds[6] = [2]int64{qOff, qOff}
		points[i] = levelgen.ClimatePoint{Bounds: bounds, Biome: uint8(ob)}
	}
	return points, nil
}

func parseClimateParam(tag nbt.Tag) (int64, int64, error) {
	if v, ok := nbt.FloatValue(tag); ok {
		if v < -2 || v > 2 {
			return 0, 0, fmt.Errorf("value %v is outside -2..2", v)
		}
		q := int64(float32(v * 10000))
		return q, q, nil
	}
	switch v := tag.(type) {
	case nbt.List:
		if len(v.Items) != 2 {
			return 0, 0, fmt.Errorf("interval list has %d items, want 2", len(v.Items))
		}
		lo, ok1 := nbt.FloatValue(v.Items[0])
		hi, ok2 := nbt.FloatValue(v.Items[1])
		if !ok1 || !ok2 || lo < -2 || hi > 2 || lo > hi {
			return 0, 0, fmt.Errorf("interval [%v, %v] is invalid", lo, hi)
		}
		return int64(float32(lo * 10000)), int64(float32(hi * 10000)), nil
	case nbt.Compound:
		lo, ok1 := nbt.FloatField(v, "min")
		hi, ok2 := nbt.FloatField(v, "max")
		if !ok1 || !ok2 || lo < -2 || hi > 2 || lo > hi {
			return 0, 0, fmt.Errorf("interval [%v, %v] is invalid", lo, hi)
		}
		return int64(float32(lo * 10000)), int64(float32(hi * 10000)), nil
	}
	return 0, 0, fmt.Errorf("expected number, 2-element list or {min, max}")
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
