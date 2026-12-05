package datapack

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type TestEnvironment struct {
	Type            string
	AllOf           []TestEnvironment
	Clock           string
	Time            int64
	Difficulty      uint8
	Setup, Teardown string
	Rules           []TestRule
	Weather         int
	Timelines       []registry.EnvTimeline
}

type TestRule struct {
	ID    string
	Value int32
}

var testEnvironmentTypes = []string{"minecraft:all_of", "minecraft:clock_time", "minecraft:difficulty",
	"minecraft:function", "minecraft:game_rules", "minecraft:timeline_attributes", "minecraft:weather"}

var testWeathers = []string{"clear", "rain", "thunder"}

var testDifficulties = []string{"peaceful", "easy", "normal", "hard"}

type TestEnvironments struct {
	Entry func(id string) (nbt.Tag, bool)
	Rule  func(id string) (isBool bool, min, max int32, ok bool)
}

const maxEnvironmentDepth = 64

func DecodeTestEnvironment(tag nbt.Tag, envs TestEnvironments) (TestEnvironment, error) {
	return decodeEnvironmentHolder(tag, envs, 0)
}

func decodeEnvironmentHolder(tag nbt.Tag, envs TestEnvironments, depth int) (TestEnvironment, error) {
	if depth > maxEnvironmentDepth {
		return TestEnvironment{}, errors.New("test environments nest too deep")
	}
	tag = nbt.ListElement(tag)
	if s, ok := tag.(nbt.String); ok {
		if !protocol.ValidIdentifier(string(s)) {
			return TestEnvironment{}, errors.New("environment is no identifier")
		}
		id := registry.Qualify(string(s))
		entry, ok := envs.Entry(id)
		if !ok {
			return TestEnvironment{}, errors.New("unknown test environment " + id)
		}
		tag = entry
	}
	c, ok := tag.(nbt.Compound)
	if !ok {
		return TestEnvironment{}, errors.New("environment is not a map")
	}
	return decodeEnvironment(c, envs, depth)
}

func decodeEnvironment(c nbt.Compound, envs TestEnvironments, depth int) (TestEnvironment, error) {
	var env TestEnvironment
	typ, ok := c["type"].(nbt.String)
	if !ok || !protocol.ValidIdentifier(string(typ)) {
		return env, errors.New("environment has no type")
	}
	env.Type = registry.Qualify(string(typ))
	if !slices.Contains(testEnvironmentTypes, env.Type) {
		return env, errors.New("unknown test environment type " + env.Type)
	}
	switch env.Type {
	case "minecraft:all_of":
		list, ok := c["definitions"].(nbt.List)
		if !ok {
			return env, errors.New("all_of has no definitions")
		}
		env.AllOf = make([]TestEnvironment, 0, len(list.Items))
		for _, item := range list.Items {
			def, err := decodeEnvironmentHolder(item, envs, depth+1)
			if err != nil {
				return env, err
			}
			env.AllOf = append(env.AllOf, def)
		}
	case "minecraft:clock_time":
		clock, ok := c["clock"].(nbt.String)
		if !ok || !protocol.ValidIdentifier(string(clock)) {
			return env, errors.New("clock_time has no clock")
		}
		env.Clock = registry.Qualify(string(clock))
		if r, _ := registry.Get("minecraft:world_clock"); r.ID(env.Clock) < 0 {
			return env, errors.New("unknown world clock " + env.Clock)
		}
		v, ok := nbt.IntValue(c["time"])
		if !ok || v < 0 {
			return env, errors.New("clock_time's time is out of range")
		}
		env.Time = int64(v)
	case "minecraft:difficulty":
		name, _ := c["difficulty"].(nbt.String)
		d := slices.Index(testDifficulties, string(name))
		if d < 0 {
			return env, errors.New("unknown difficulty " + string(name))
		}
		env.Difficulty = uint8(d)
	case "minecraft:function":
		for key, into := range map[string]*string{"setup": &env.Setup, "teardown": &env.Teardown} {
			t, has := c[key]
			if !has {
				continue
			}
			s, ok := t.(nbt.String)
			if !ok || !protocol.ValidIdentifier(string(s)) {
				return env, errors.New(key + " is no identifier")
			}
			*into = registry.Qualify(string(s))
		}
	case "minecraft:game_rules":
		rules, ok := c["rules"].(nbt.Compound)
		if !ok {
			return env, errors.New("game_rules has no rules")
		}
		var err error
		if env.Rules, err = decodeTestRules(rules, envs); err != nil {
			return env, err
		}
	case "minecraft:timeline_attributes":
		list, ok := c["timelines"].(nbt.List)
		if !ok {
			return env, errors.New("timeline_attributes has no timelines")
		}
		for _, item := range list.Items {
			tl, err := decodeTestTimeline(nbt.ListElement(item))
			if err != nil {
				return env, err
			}
			env.Timelines = append(env.Timelines, tl)
		}
	case "minecraft:weather":
		name, _ := c["weather"].(nbt.String)
		if env.Weather = slices.Index(testWeathers, string(name)); env.Weather < 0 {
			return env, errors.New("unknown weather " + string(name))
		}
	}
	return env, nil
}

func decodeTestRules(rules nbt.Compound, envs TestEnvironments) ([]TestRule, error) {
	out := make([]TestRule, 0, len(rules))
	for _, key := range slices.Sorted(maps.Keys(rules)) {
		if !protocol.ValidIdentifier(key) {
			return nil, errors.New("game rule " + key + " is no identifier")
		}
		id, vanilla := strings.CutPrefix(registry.Qualify(key), "minecraft:")
		isBool, lo, hi, ok := envs.Rule(id)
		if !vanilla || !ok {
			return nil, errors.New("unknown game rule " + key)
		}
		f, ok := nbt.NumberValue(rules[key])
		v, _ := nbt.IntValue(rules[key])
		switch {
		case !ok:
			return nil, errors.New("game rule " + key + " is no number")
		case isBool:
			v = 0
			if f != 0 {
				v = 1
			}
		case v < lo || v > hi:
			return nil, errors.New("game rule " + key + " is out of range")
		}
		out = append(out, TestRule{ID: id, Value: v})
	}
	return out, nil
}
