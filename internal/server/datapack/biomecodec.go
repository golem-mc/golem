package datapack

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// BiomeSpawner is one entry of a biome's natural_mob_spawns category list.
// vanilla: MobSpawnSettings.SpawnerData, Weighted
type BiomeSpawner struct {
	Type     registry.EntityType
	Weight   int
	MinCount int
	MaxCount int
}

// BiomeSpawnCost is a biome's spawn cost for one entity type.
// vanilla: MobSpawnSettings.MobSpawnCost
type BiomeSpawnCost struct {
	Type   registry.EntityType
	Charge float64
	Budget float64
}

// BiomeOverride is the server-side part of a data pack biome definition:
// its climate, natural mob spawn lists, spawn costs and chunk-generation
// creature probability.
// vanilla: Biome.DIRECT_CODEC, MobSpawnSettings.CODEC
type BiomeOverride struct {
	Climate             registry.BiomeClimate
	Spawners            [registry.MobCategoryCount][]BiomeSpawner
	SpawnCosts          []BiomeSpawnCost
	CreatureProbability float32
	// EnvAttributes are the biome's float and discrete environment
	// modifiers; never nil, so an override replaces the built-in map whole.
	EnvAttributes map[string]registry.EnvFloatEntry
}

// EnvAttributeError is an environment attribute entry vanilla's biome codec
// rejects, which fails world loading.
type EnvAttributeError struct{ Err error }

func (e *EnvAttributeError) Error() string { return e.Err.Error() }
func (e *EnvAttributeError) Unwrap() error { return e.Err }

// normalizeBiomeAttribute omits a null alpha so both the gameplay and network
// codecs apply FloatWithAlpha's default of one.
func normalizeBiomeAttribute(entry any) {
	wrap, _ := entry.(map[string]any)
	if wrap["modifier"] == "alpha_blend" {
		arg, _ := wrap["argument"].(map[string]any)
		if arg["alpha"] == nil {
			delete(arg, "alpha")
		}
	}
}

// jsonBoolOperand checks float operands before NBT conversion turns booleans
// into numeric bytes.
func jsonBoolOperand(entry any) bool {
	if wrap, ok := entry.(map[string]any); ok && wrap["modifier"] != nil {
		entry = wrap["argument"]
		if arg, ok := entry.(map[string]any); ok && wrap["modifier"] == "alpha_blend" {
			_, valueBool := arg["value"].(bool)
			_, alphaBool := arg["alpha"].(bool)
			return valueBool || alphaBool
		}
	}
	_, ok := entry.(bool)
	return ok
}

const (
	attrNaturalMobSpawns     = "minecraft:gameplay/natural_mob_spawns"
	attrCreatureSpawnProb    = "minecraft:gameplay/creature_world_gen_spawn_probability"
	defaultCreatureSpawnProb = float32(0.1)
)

// DecodeBiome parses a worldgen/biome JSON file's climate and mob spawn
// settings, rejecting values vanilla's codec refuses.
// vanilla: Biome.DIRECT_CODEC, Biome.ClimateSettings.CODEC, MobSpawnSettings.CODEC
func DecodeBiome(data []byte) (BiomeOverride, error) {
	var raw struct {
		HasPrecipitation    *bool           `json:"has_precipitation"`
		Temperature         *float32        `json:"temperature"`
		TemperatureModifier string          `json:"temperature_modifier"`
		Downfall            *float32        `json:"downfall"`
		Attributes          json.RawMessage `json:"attributes"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return BiomeOverride{}, err
	}
	if raw.HasPrecipitation == nil {
		return BiomeOverride{}, fmt.Errorf("missing has_precipitation")
	}
	if raw.Temperature == nil {
		return BiomeOverride{}, fmt.Errorf("missing temperature")
	}
	if raw.Downfall == nil {
		return BiomeOverride{}, fmt.Errorf("missing downfall")
	}
	var frozen bool
	switch raw.TemperatureModifier {
	case "", "none":
	case "frozen":
		frozen = true
	default:
		return BiomeOverride{}, fmt.Errorf("unknown temperature_modifier %q", raw.TemperatureModifier)
	}
	out := BiomeOverride{
		Climate: registry.BiomeClimate{
			Precipitation: *raw.HasPrecipitation,
			Temperature:   *raw.Temperature,
			Frozen:        frozen,
		},
		CreatureProbability: defaultCreatureSpawnProb,
		EnvAttributes:       map[string]registry.EnvFloatEntry{},
	}
	if len(raw.Attributes) == 0 {
		return out, nil
	}
	var attrs map[string]json.RawMessage
	if err := json.Unmarshal(raw.Attributes, &attrs); err != nil {
		return BiomeOverride{}, &EnvAttributeError{fmt.Errorf("attributes: %w", err)}
	}
	seen := make(map[string]bool, len(attrs))
	envTags := nbt.Compound{}
	for k, v := range attrs {
		q := registry.Qualify(k)
		if seen[q] {
			return BiomeOverride{}, &EnvAttributeError{fmt.Errorf("duplicate attribute %s", q)}
		}
		seen[q] = true
		attr, known := registry.EnvAttributeByName(q)
		if !known {
			return BiomeOverride{}, &EnvAttributeError{fmt.Errorf("unknown attribute %s", q)}
		}
		if !attr.Positional {
			return BiomeOverride{}, &EnvAttributeError{fmt.Errorf("%s: attribute is not positional", k)}
		}
		if attr.Float || attr.Discrete {
			entry, err := decodeJSONValue(v)
			if err != nil {
				return BiomeOverride{}, &EnvAttributeError{fmt.Errorf("%s: %w", k, err)}
			}
			normalizeBiomeAttribute(entry)
			if !attr.Discrete && jsonBoolOperand(entry) {
				return BiomeOverride{}, &EnvAttributeError{fmt.Errorf("%s: argument does not match attribute type", k)}
			}
			tag, err := protocol.JSONValueTag(entry)
			if err != nil {
				return BiomeOverride{}, &EnvAttributeError{fmt.Errorf("%s: %w", k, err)}
			}
			envTags[q] = tag
		}
		switch q {
		case attrNaturalMobSpawns:
			spawners, costs, err := decodeBiomeMobSpawns(v)
			if err != nil {
				return BiomeOverride{}, fmt.Errorf("%s: %w", attrNaturalMobSpawns, err)
			}
			out.Spawners = spawners
			out.SpawnCosts = costs
		}
	}
	if len(envTags) > 0 {
		entries, err := registry.DecodeEnvEntries(envTags)
		if err != nil {
			return BiomeOverride{}, &EnvAttributeError{err}
		}
		out.EnvAttributes = entries
		if e, ok := entries[attrCreatureSpawnProb]; ok {
			attr, _ := registry.EnvAttributeByName(attrCreatureSpawnProb)
			out.CreatureProbability = attr.Sanitize(e.Apply(attr.Default))
		}
	}
	return out, nil
}

// decodeBiomeMobSpawns reads the natural_mob_spawns attribute entry, either a
// direct MobSpawnSettings object or an overlay modifier wrapper.
// vanilla: EnvironmentAttributeMap.Entry.createCodec, AttributeModifier.MOB_SPAWN_SETTINGS_LIBRARY
func decodeBiomeMobSpawns(raw json.RawMessage) ([registry.MobCategoryCount][]BiomeSpawner, []BiomeSpawnCost, error) {
	var wrap struct {
		Modifier *string         `json:"modifier"`
		Argument json.RawMessage `json:"argument"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return [registry.MobCategoryCount][]BiomeSpawner{}, nil, err
	}
	body := raw
	if wrap.Modifier != nil {
		if *wrap.Modifier != "overlay" {
			return [registry.MobCategoryCount][]BiomeSpawner{}, nil, fmt.Errorf("unknown modifier %q", *wrap.Modifier)
		}
		if len(wrap.Argument) == 0 || bytes.Equal(bytes.TrimSpace(wrap.Argument), []byte("null")) {
			return [registry.MobCategoryCount][]BiomeSpawner{}, nil, fmt.Errorf("missing argument")
		}
		body = wrap.Argument
	}
	var settings struct {
		SpawnsByCategory map[string]json.RawMessage `json:"spawns_by_category"`
		SpawnCosts       map[string]json.RawMessage `json:"spawn_costs"`
	}
	if err := json.Unmarshal(body, &settings); err != nil {
		return [registry.MobCategoryCount][]BiomeSpawner{}, nil, err
	}
	if settings.SpawnsByCategory == nil {
		return [registry.MobCategoryCount][]BiomeSpawner{}, nil, fmt.Errorf("missing spawns_by_category")
	}
	if settings.SpawnCosts == nil {
		return [registry.MobCategoryCount][]BiomeSpawner{}, nil, fmt.Errorf("missing spawn_costs")
	}
	var spawners [registry.MobCategoryCount][]BiomeSpawner
	for catName, listRaw := range settings.SpawnsByCategory {
		cat, ok := registry.MobCategoryByName(catName)
		if !ok {
			return [registry.MobCategoryCount][]BiomeSpawner{}, nil, fmt.Errorf("unknown mob category %q", catName)
		}
		var entries []json.RawMessage
		if err := json.Unmarshal(listRaw, &entries); err != nil {
			return [registry.MobCategoryCount][]BiomeSpawner{}, nil, fmt.Errorf("spawns_by_category.%s: %w", catName, err)
		}
		if len(entries) == 0 {
			continue
		}
		list := make([]BiomeSpawner, 0, len(entries))
		for _, entryRaw := range entries {
			entry, err := decodeBiomeSpawner(entryRaw)
			if err != nil {
				return [registry.MobCategoryCount][]BiomeSpawner{}, nil, fmt.Errorf("spawns_by_category.%s: %w", catName, err)
			}
			list = append(list, entry)
		}
		spawners[cat] = list
	}
	var costs []BiomeSpawnCost
	for typeName, costRaw := range settings.SpawnCosts {
		et, ok := registry.EntityTypeByName(registry.Qualify(typeName))
		if !ok {
			return [registry.MobCategoryCount][]BiomeSpawner{}, nil, fmt.Errorf("unknown entity type %q in spawn_costs", typeName)
		}
		var c struct {
			Charge       *float64 `json:"charge"`
			EnergyBudget *float64 `json:"energy_budget"`
		}
		if err := json.Unmarshal(costRaw, &c); err != nil {
			return [registry.MobCategoryCount][]BiomeSpawner{}, nil, fmt.Errorf("spawn_costs.%s: %w", typeName, err)
		}
		if c.Charge == nil {
			return [registry.MobCategoryCount][]BiomeSpawner{}, nil, fmt.Errorf("spawn_costs.%s: missing charge", typeName)
		}
		if c.EnergyBudget == nil {
			return [registry.MobCategoryCount][]BiomeSpawner{}, nil, fmt.Errorf("spawn_costs.%s: missing energy_budget", typeName)
		}
		costs = append(costs, BiomeSpawnCost{Type: et, Charge: *c.Charge, Budget: *c.EnergyBudget})
	}
	slices.SortFunc(costs, func(a, b BiomeSpawnCost) int {
		return strings.Compare(a.Type.Name(), b.Type.Name())
	})
	return spawners, costs, nil
}

// decodeBiomeSpawner parses one Weighted<MobSpawnSettings.SpawnerData>.
// vanilla: Weighted.codec, MobSpawnSettings.SpawnerData.CODEC
func decodeBiomeSpawner(raw json.RawMessage) (BiomeSpawner, error) {
	var s struct {
		Type   *string         `json:"type"`
		Weight *int            `json:"weight"`
		Count  json.RawMessage `json:"count"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return BiomeSpawner{}, err
	}
	if s.Type == nil {
		return BiomeSpawner{}, fmt.Errorf("missing type")
	}
	et, ok := registry.EntityTypeByName(registry.Qualify(*s.Type))
	if !ok {
		return BiomeSpawner{}, fmt.Errorf("unknown entity type %q", *s.Type)
	}
	// vanilla: MobSpawnSettings.SpawnerData constructor replaces MISC with PIG
	if et.Category() == registry.MobCategoryMisc {
		et = registry.EntityTypePig
	}
	if s.Weight == nil {
		return BiomeSpawner{}, fmt.Errorf("missing weight")
	}
	if *s.Weight < 0 || *s.Weight > math.MaxInt32 {
		return BiomeSpawner{}, fmt.Errorf("weight %d out of range", *s.Weight)
	}
	if len(s.Count) == 0 || bytes.Equal(bytes.TrimSpace(s.Count), []byte("null")) {
		return BiomeSpawner{}, fmt.Errorf("missing count")
	}
	count, err := decodeIntRange(s.Count)
	if err != nil {
		return BiomeSpawner{}, fmt.Errorf("count: %w", err)
	}
	return BiomeSpawner{
		Type:     et,
		Weight:   *s.Weight,
		MinCount: int(count.Min),
		MaxCount: int(count.Max),
	}, nil
}
