package datapack

import (
	"errors"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type TestInstance struct {
	Type                           string
	Function                       string
	Environment                    string
	Env                            TestEnvironment
	Dimension                      string
	Structure                      string
	Rotation                       int32
	Padding                        int32
	MaxTicks, SetupTicks           int32
	MaxAttempts, RequiredSuccesses int32
	Required                       bool
	SkyAccess                      bool
}

var testRotations = []string{"none", "clockwise_90", "180", "counterclockwise_90"}

func DecodeTestInstance(tag nbt.Tag, envs TestEnvironments) (TestInstance, error) {
	c, ok := tag.(nbt.Compound)
	if !ok {
		return TestInstance{}, errors.New("not a map")
	}
	id := func(key string, required bool) (string, error) {
		t, has := c[key]
		if !has {
			if required {
				return "", errors.New("no key " + key)
			}
			return "", nil
		}
		s, ok := t.(nbt.String)
		if !ok || !protocol.ValidIdentifier(string(s)) {
			return "", errors.New(key + " is no identifier")
		}
		return registry.Qualify(string(s)), nil
	}
	intIn := func(key string, required bool, def, lo, hi float64) (int32, error) {
		t, has := c[key]
		if !has {
			if required {
				return 0, errors.New("no key " + key)
			}
			return int32(def), nil
		}
		v, ok := nbt.NumberValue(t)
		if !ok || v < lo || v > hi {
			return 0, errors.New(key + " is out of range")
		}
		return int32(v), nil
	}
	var ti TestInstance
	var err error
	if ti.Type, err = id("type", true); err != nil {
		return ti, err
	}
	switch ti.Type {
	case "minecraft:block_based":
	case "minecraft:function":
		if ti.Function, err = id("function", true); err != nil {
			return ti, err
		}
	default:
		return ti, errors.New("unknown test instance type " + ti.Type)
	}
	if _, inline := c["environment"].(nbt.Compound); !inline {
		if ti.Environment, err = id("environment", true); err != nil {
			return ti, err
		}
	}
	if ti.Env, err = DecodeTestEnvironment(c["environment"], envs); err != nil {
		return ti, err
	}
	if ti.Dimension, err = id("dimension", false); err != nil {
		return ti, err
	}
	if ti.Dimension == "" {
		ti.Dimension = "minecraft:overworld"
	}
	if ti.Structure, err = id("structure", true); err != nil {
		return ti, err
	}
	const maxInt = 1<<31 - 1
	for _, f := range []struct {
		key      string
		required bool
		lo       float64
		into     *int32
	}{{"max_ticks", true, 1, &ti.MaxTicks}, {"setup_ticks", false, 0, &ti.SetupTicks},
		{"max_attempts", false, 1, &ti.MaxAttempts}, {"required_successes", false, 1, &ti.RequiredSuccesses}} {
		if *f.into, err = intIn(f.key, f.required, f.lo, f.lo, maxInt); err != nil {
			return ti, err
		}
	}
	ti.Required = true
	for _, key := range []string{"required", "manual_only", "sky_access"} {
		if t, has := c[key]; has {
			v, ok := nbt.NumberValue(t)
			if !ok {
				return ti, errors.New(key + " is no boolean")
			}
			switch key {
			case "required":
				ti.Required = int8(int64(v)) != 0
			case "sky_access":
				ti.SkyAccess = int8(int64(v)) != 0
			}
		}
	}
	if ti.Padding, err = intIn("padding", false, 0, 0, 128); err != nil {
		return ti, err
	}
	if t, has := c["rotation"]; has {
		s, _ := t.(nbt.String)
		if ti.Rotation = int32(slices.Index(testRotations, string(s))); ti.Rotation < 0 {
			return ti, errors.New("unknown rotation " + nbt.Stringify(t))
		}
	}
	return ti, nil
}
