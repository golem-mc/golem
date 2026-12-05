package datapack

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func init() {
	registry.DecodeContextProvider = func(data []byte, float bool) (registry.LootNumber, string) {
		return (lootDecoder{ResourceDecoder: liveResourceDecoder()}).decodeProviderJSON(data, float)
	}
}

func ValidatePackContextProviders(layers *registry.PackLayers, ints, floats map[string][]byte) error {
	d := lootDecoder{ResourceDecoder: NewResourceDecoder(layers)}
	for _, entries := range []struct {
		kind  string
		float bool
		files map[string][]byte
	}{
		{"context_int_provider", false, ints},
		{"context_float_provider", true, floats},
	} {
		for _, name := range sortedKeys(entries.files) {
			if _, msg := d.decodeProviderJSON(entries.files[name], entries.float); msg != "" {
				return fmt.Errorf("%s %s: %s", entries.kind, name, msg)
			}
		}
	}
	return nil
}

func (d lootDecoder) decodeProviderJSON(data []byte, float bool) (registry.LootNumber, string) {
	tag, err := JSONTag(data)
	if err != nil {
		return nil, err.Error()
	}
	if !json.Valid(data) {
		return nil, "trailing data after the JSON value"
	}
	decode := d.decodeInt
	if float {
		decode = d.decodeFloat
	}
	n, msg, err := decode(tag)
	if err != nil {
		return nil, err.Error()
	}
	return n, msg
}

const partialMark = "\x00"

const WeightOverflowMsg = "Sum of weights must be <= 2147483647"

var ErrWeightOverflow = errors.New(WeightOverflowMsg) //nolint:staticcheck // vanilla's wording

func settled(p registry.LootNumber, msg string) (registry.LootNumber, string) {
	if rest, ok := strings.CutPrefix(msg, partialMark); ok {
		return nil, rest
	}
	return p, msg
}

func eitherNumberOr(p registry.LootNumber, msg string) (registry.LootNumber, string) {
	if msg == "" || strings.HasPrefix(msg, partialMark) {
		return p, msg
	}
	return nil, "Failed to parse either. First: Not a number; Second: " + msg
}

func DecodeIntProvider(tag nbt.Tag) (registry.LootNumber, string, error) {
	return (lootDecoder{ResourceDecoder: liveResourceDecoder(), nbtInput: true}).decodeInt(tag)
}

func (d lootDecoder) decodeInt(tag nbt.Tag) (registry.LootNumber, string, error) {
	return decodeProvider(tag, d.intOrPartial)
}

func (d lootDecoder) intOrPartial(tag nbt.Tag) (registry.LootNumber, string) {
	if v, ok := nbt.IntValue(tag); ok {
		return registry.LootConstant{Value: float64(v)}, ""
	}
	return eitherNumberOr(d.decodeTyped(tag, "context_int_provider_type", intTypes))
}

func DecodeFloatProvider(tag nbt.Tag) (registry.LootNumber, string, error) {
	return (lootDecoder{ResourceDecoder: liveResourceDecoder(), nbtInput: true}).decodeFloat(tag)
}

func (d lootDecoder) decodeFloat(tag nbt.Tag) (registry.LootNumber, string, error) {
	return decodeProvider(tag, d.floatOrPartial)
}

func (d lootDecoder) floatOrPartial(tag nbt.Tag) (registry.LootNumber, string) {
	if v, ok := nbt.FloatValue(tag); ok {
		return registry.LootConstant{Value: float64(v)}, ""
	}
	return eitherNumberOr(d.decodeTyped(tag, "context_float_provider_type", floatTypes))
}

func decodeProvider(tag nbt.Tag, decode func(nbt.Tag) (registry.LootNumber, string)) (n registry.LootNumber, msg string, err error) {
	defer recoverLoot(&err)
	n, msg = settled(decode(tag))
	return n, msg, nil
}

func ProviderRef(name string, float bool) (registry.LootNumber, string) {
	return lootDecoder{}.providerRef(name, float)
}

func (d lootDecoder) providerRef(name string, float bool) (registry.LootNumber, string) {
	key := registry.Qualify(name)
	if !d.layers.HasContextProvider(key, float) {
		return nil, "Unknown element: " + name
	}
	return registry.LootProviderRef{Name: key, Float: float}, ""
}

func (d lootDecoder) decodeCondition(tag nbt.Tag) (registry.LootCondition, string) {
	if s, ok := tag.(nbt.String); ok {
		return registry.LootReferenceCondition{Name: registry.Qualify(string(s))}, ""
	}
	data, err := json.Marshal(TagJSON(tag))
	if err != nil {
		return nil, err.Error()
	}
	cond, err := d.decodePredicate(data)
	if errors.Is(err, ErrWeightOverflow) {
		panic(lootFailure{msg: WeightOverflowMsg, overflow: true})
	}
	if err != nil {
		return nil, err.Error()
	}
	return cond, ""
}

func conditionalOf(nested func(lootDecoder, nbt.Tag) (registry.LootNumber, string)) (conditional, dispatcher providerDecoder) {
	optional := func(d lootDecoder, c nbt.Compound, key string) (registry.LootNumber, string) {
		if t, ok := c[key]; ok {
			return nested(d, t)
		}
		return nil, ""
	}
	condField := func(d lootDecoder, c nbt.Compound) (registry.LootCondition, string) {
		t, msg := fieldOf(c, "condition")
		if msg != "" {
			return nil, msg
		}
		return d.decodeCondition(t)
	}
	required := func(d lootDecoder, c nbt.Compound, key string) (registry.LootNumber, string) {
		t, msg := fieldOf(c, key)
		if msg != "" {
			return nil, msg
		}
		return nested(d, t)
	}
	conditional = func(d lootDecoder, c nbt.Compound) (registry.LootNumber, string) {
		test, testMsg := condField(d, c)
		onTrue, onTrueMsg := required(d, c, "on_true")
		onFalse, onFalseMsg := optional(d, c, "on_false")
		if msg := registry.JoinFieldErrors(onFalseMsg, onTrueMsg, testMsg); msg != "" {
			return nil, msg
		}
		return registry.LootConditional{Condition: test, OnTrue: onTrue, OnFalse: onFalse}, ""
	}
	decodeCases := func(d lootDecoder, c nbt.Compound) ([]registry.LootDispatchCase, string) {
		casesTag, msg := fieldOf(c, "cases")
		if msg != "" {
			return nil, msg
		}
		items, ok := listItems(casesTag)
		if !ok {
			return nil, "Not a list: " + nbt.Stringify(casesTag)
		}
		cases, caseMsgs := decodeEach(items, func(e nbt.Tag) (registry.LootDispatchCase, string) {
			cc, ok := e.(nbt.Compound)
			if !ok {
				return registry.LootDispatchCase{}, "Not a map: " + nbt.Stringify(e)
			}
			test, testMsg := condField(d, cc)
			v, valueMsg := required(d, cc, "value")
			if msg := registry.JoinFieldErrors(valueMsg, testMsg); msg != "" {
				return registry.LootDispatchCase{}, msg
			}
			return registry.LootDispatchCase{Condition: test, Value: v}, ""
		})
		if msg := registry.JoinFieldErrors(caseMsgs...); msg != "" {
			return cases, partialMark + msg
		}
		return cases, ""
	}
	dispatcher = func(d lootDecoder, c nbt.Compound) (registry.LootNumber, string) {
		cases, casesMsg := decodeCases(d, c)
		def, defaultMsg := optional(d, c, "default")
		casesErr, partial := strings.CutPrefix(casesMsg, partialMark)
		if msg := registry.JoinFieldErrors(defaultMsg, casesErr); msg != "" {
			if casesErr == "" || partial {
				return registry.LootDispatcher{Cases: cases, Default: def}, partialMark + msg
			}
			return nil, msg
		}
		return registry.LootDispatcher{Cases: cases, Default: def}, ""
	}
	return conditional, dispatcher
}

type providerDecoder = func(lootDecoder, nbt.Compound) (registry.LootNumber, string)

type providerTypes map[string]providerDecoder

func (d lootDecoder) decodeTyped(tag nbt.Tag, registryName string, types providerTypes) (registry.LootNumber, string) {
	c, ok := tag.(nbt.Compound)
	if !ok {
		return nil, "Not a map: " + nbt.Stringify(tag)
	}
	typeTag, ok := c["type"]
	if !ok {
		return nil, "No key type in " + mapLike(c)
	}
	s, ok := typeTag.(nbt.String)
	if !ok {
		return nil, "Not a string: " + nbt.Stringify(typeTag)
	}
	name := registry.Qualify(string(s))
	if decode, ok := types[strings.TrimPrefix(name, "minecraft:")]; ok && strings.HasPrefix(name, "minecraft:") {
		return decode(d, c)
	}
	return nil, "Unknown registry key in ResourceKey[minecraft:root / minecraft:" + registryName + "]: " + name
}

func mapLike(c nbt.Compound) string { return "MapLike[" + nbt.Stringify(c) + "]" }

func fieldOf(c nbt.Compound, key string) (nbt.Tag, string) {
	t, ok := c[key]
	if !ok {
		return nil, "No key " + key + " in " + mapLike(c)
	}
	return t, ""
}

func (d lootDecoder) nestedInt(c nbt.Compound, key string) (registry.LootNumber, string) {
	t, msg := fieldOf(c, key)
	if msg != "" {
		return nil, msg
	}
	return d.nestedIntTag(t)
}

func (d lootDecoder) nestedIntTag(t nbt.Tag) (registry.LootNumber, string) {
	return settled(d.nestedIntOrPartial(t))
}

func (d lootDecoder) nestedIntOrPartial(t nbt.Tag) (registry.LootNumber, string) {
	if s, ok := t.(nbt.String); ok {
		return d.providerRef(string(s), false)
	}
	return d.intOrPartial(t)
}

func (d lootDecoder) nestedFloat(c nbt.Compound, key string) (registry.LootNumber, string) {
	t, msg := fieldOf(c, key)
	if msg != "" {
		return nil, msg
	}
	return d.nestedFloatTag(t)
}

func (d lootDecoder) nestedFloatTag(t nbt.Tag) (registry.LootNumber, string) {
	return settled(d.nestedFloatOrPartial(t))
}

func (d lootDecoder) nestedFloatOrPartial(t nbt.Tag) (registry.LootNumber, string) {
	if s, ok := t.(nbt.String); ok {
		return d.providerRef(string(s), true)
	}
	return d.floatOrPartial(t)
}

func listItems(t nbt.Tag) ([]nbt.Tag, bool) {
	if l, ok := t.(nbt.List); ok {
		return l.Items, true
	}
	seq := nbt.CollectionValues(t)
	if seq == nil {
		return nil, false
	}
	return slices.Collect(seq), true
}

func decodeEach[T any](items []nbt.Tag, one func(nbt.Tag) (T, string)) ([]T, []string) {
	var out []T
	var msgs []string
	for _, item := range items {
		v, msg := one(item)
		rest, partial := strings.CutPrefix(msg, partialMark)
		if msg == "" || partial {
			out = append(out, v)
		}
		if rest != "" {
			msgs = append(msgs, rest)
		}
	}
	slices.Reverse(msgs)
	return out, msgs
}

func listOf[T any](c nbt.Compound, key string, one func(nbt.Tag) (T, string)) ([]T, string) {
	t, msg := fieldOf(c, key)
	if msg != "" {
		return nil, msg
	}
	items, ok := listItems(t)
	if !ok {
		return nil, "Not a list: " + nbt.Stringify(t)
	}
	out := make([]T, 0, len(items))
	for _, item := range items {
		v, msg := one(item)
		if msg != "" {
			return nil, msg
		}
		out = append(out, v)
	}
	return out, ""
}

func unary(nested func(lootDecoder, nbt.Compound, string) (registry.LootNumber, string), op string) providerDecoder {
	return func(d lootDecoder, c nbt.Compound) (registry.LootNumber, string) {
		in, msg := nested(d, c, "input")
		if msg != "" {
			return nil, msg
		}
		return registry.LootUnary{Op: op, Input: in}, ""
	}
}

func binary(nested func(lootDecoder, nbt.Compound, string) (registry.LootNumber, string), op, leftKey, rightKey string) providerDecoder {
	return func(d lootDecoder, c nbt.Compound) (registry.LootNumber, string) {
		l, lMsg := nested(d, c, leftKey)
		r, rMsg := nested(d, c, rightKey)
		if msg := registry.JoinFieldErrors(rMsg, lMsg); msg != "" {
			return nil, msg
		}
		return registry.LootBinary{Op: op, Left: l, Right: r}, ""
	}
}

func aggregate(nested func(lootDecoder, nbt.Tag) (registry.LootNumber, string), op string) providerDecoder {
	return func(d lootDecoder, c nbt.Compound) (registry.LootNumber, string) {
		ins, msg := listOf(c, "inputs", func(t nbt.Tag) (registry.LootNumber, string) { return nested(d, t) })
		if msg != "" {
			return nil, msg
		}
		if op == "add" {
			return registry.LootSum{Summands: ins}, ""
		}
		return registry.LootAggregate{Op: op, Inputs: ins}, ""
	}
}

func weightedChoice(nested func(lootDecoder, nbt.Tag) (registry.LootNumber, string)) providerDecoder {
	return func(d lootDecoder, c nbt.Compound) (registry.LootNumber, string) {
		t, msg := fieldOf(c, "distribution")
		if msg != "" {
			return nil, msg
		}
		items, ok := listItems(t)
		if !ok {
			return nil, "Not a list: " + nbt.Stringify(t)
		}
		type entry struct {
			value  registry.LootNumber
			weight int32
		}
		entries, msgs := decodeEach(items, func(item nbt.Tag) (entry, string) {
			v, weight, msg := weightedEntry(d, item, nested)
			return entry{v, weight}, msg
		})
		var out registry.LootWeightedList
		var total int64
		for _, e := range entries {
			out.Values = append(out.Values, e.value)
			out.Weights = append(out.Weights, int64(e.weight))
			total += int64(e.weight)
		}
		if total > math.MaxInt32 {
			panic(lootFailure{msg: WeightOverflowMsg, overflow: true})
		}
		if total == 0 {
			msg := registry.JoinFieldErrors(append(msgs, "Weighted list must contain at least one entry with non-zero weight")...)
			return nil, msg
		}
		if msg := registry.JoinFieldErrors(msgs...); msg != "" {
			return out, partialMark + msg
		}
		return out, ""
	}
}

func weightedEntry(d lootDecoder, item nbt.Tag, nested func(lootDecoder, nbt.Tag) (registry.LootNumber, string)) (registry.LootNumber, int32, string) {
	entry, ok := item.(nbt.Compound)
	if !ok {
		return nil, 0, "Not a map: " + nbt.Stringify(item)
	}
	var v registry.LootNumber
	data, dataMsg := fieldOf(entry, "data")
	if dataMsg == "" {
		v, dataMsg = nested(d, data)
	}
	var weight int32
	w, weightMsg := fieldOf(entry, "weight")
	if weightMsg == "" {
		var ok bool
		if weight, ok = nbt.IntValue(w); !ok {
			weightMsg = d.notANumber(w)
		} else if weight < 0 {
			weightMsg = fmt.Sprintf("Value must be non-negative: %d", weight)
		}
	}
	dataMsg, partial := strings.CutPrefix(dataMsg, partialMark)
	if partial && weightMsg == "" {
		return v, weight, partialMark + dataMsg
	}
	if msg := registry.JoinFieldErrors(weightMsg, dataMsg); msg != "" {
		return nil, 0, msg
	}
	return v, weight, ""
}

func (d lootDecoder) notANumber(t nbt.Tag) string {
	if d.nbtInput {
		return "Not a number"
	}
	return "Not a number: " + nbt.Stringify(t)
}

var entityTargetNames = []string{"this", "attacker", "direct_attacker", "attacking_player", "target_entity", "interacting_entity"}

func scoreHolder(tag nbt.Tag, out *registry.LootScore) string {
	targetOf := func(t nbt.Tag) string {
		s, ok := t.(nbt.String)
		if !ok {
			return "Not a string: " + nbt.Stringify(t)
		}
		if !slices.Contains(entityTargetNames, string(s)) {
			return "Invalid entity target " + string(s)
		}
		out.Target = string(s)
		return ""
	}
	c, ok := tag.(nbt.Compound)
	if !ok {
		return targetOf(tag)
	}
	typeTag, msg := fieldOf(c, "type")
	if msg != "" {
		return msg
	}
	typeName, _ := typeTag.(nbt.String)
	switch registry.Qualify(string(typeName)) {
	case "minecraft:context":
		t, msg := fieldOf(c, "target")
		if msg != "" {
			return msg
		}
		return targetOf(t)
	case "minecraft:fixed":
		t, msg := fieldOf(c, "name")
		if msg != "" {
			return msg
		}
		s, ok := t.(nbt.String)
		if !ok {
			return "Not a string: " + nbt.Stringify(t)
		}
		out.Target, out.Fixed = string(s), true
		return ""
	}
	return "Unknown registry key in ResourceKey[minecraft:root / minecraft:loot_score_provider_type]: " + registry.Qualify(string(typeName))
}

func identifierField(c nbt.Compound, key string) (string, string) {
	t, msg := fieldOf(c, key)
	if msg != "" {
		return "", msg
	}
	s, ok := t.(nbt.String)
	if !ok {
		return "", "Not a string: " + nbt.Stringify(t)
	}
	if !protocol.ValidIdentifier(string(s)) {
		return "", "Not a valid resource location: " + string(s)
	}
	return registry.Qualify(string(s)), ""
}

func fallbackOf(d lootDecoder, c nbt.Compound, nested func(lootDecoder, nbt.Tag) (registry.LootNumber, string)) (registry.LootNumber, string) {
	if f, present := c["fallback"]; present {
		return nested(d, f)
	}
	return nil, ""
}

func storage(nested func(lootDecoder, nbt.Tag) (registry.LootNumber, string)) providerDecoder {
	return func(d lootDecoder, c nbt.Compound) (registry.LootNumber, string) {
		id, idMsg := identifierField(c, "storage")
		var path nbt.String
		pathTag, pathMsg := fieldOf(c, "path")
		if pathMsg == "" {
			var ok bool
			if path, ok = pathTag.(nbt.String); !ok {
				pathMsg = "Not a string: " + nbt.Stringify(pathTag)
			}
		}
		fallback, fallbackMsg := fallbackOf(d, c, nested)
		if msg := registry.JoinFieldErrors(fallbackMsg, pathMsg, idMsg); msg != "" {
			return nil, msg
		}
		return registry.LootStorage{Storage: id, Path: string(path), Fallback: fallback}, ""
	}
}

func envAttributeField(c nbt.Compound) (string, registry.EnvAttribute, string) {
	name, msg := identifierField(c, "attribute")
	if msg != "" {
		return "", registry.EnvAttribute{}, msg
	}
	a, ok := registry.EnvAttributeByName(name)
	if !ok {
		return "", registry.EnvAttribute{}, "Unknown registry key in ResourceKey[minecraft:root / minecraft:environment_attribute]: " + name
	}
	return name, a, ""
}

var intTypes, floatTypes providerTypes

func init() {
	intConditional, intDispatcher := conditionalOf(lootDecoder.nestedIntTag)
	intTypes = providerTypes{
		"environment_attribute": func(_ lootDecoder, c nbt.Compound) (registry.LootNumber, string) {
			name, _, msg := envAttributeField(c)
			if msg != "" {
				return nil, msg
			}
			return nil, name + " cannot be converted to an integer"
		},
		"conditional":       intConditional,
		"number_dispatcher": intDispatcher,
		"abs":               unary(lootDecoder.nestedInt, "abs"),
		"negate":            unary(lootDecoder.nestedInt, "negate"),
		"sub":               binary(lootDecoder.nestedInt, "sub", "left", "right"),
		"mod":               binary(lootDecoder.nestedInt, "mod", "left", "right"),
		"div":               binary(lootDecoder.nestedInt, "div", "left", "right"),
		"floor_div":         binary(lootDecoder.nestedInt, "floor_div", "left", "right"),
		"floor_mod":         binary(lootDecoder.nestedInt, "floor_mod", "left", "right"),
		"pow":               binary(lootDecoder.nestedInt, "pow", "base", "exponent"),
		"add":               aggregate(lootDecoder.nestedIntTag, "add"),
		"mul":               aggregate(lootDecoder.nestedIntTag, "mul"),
		"max":               aggregate(lootDecoder.nestedIntTag, "max"),
		"min":               aggregate(lootDecoder.nestedIntTag, "min"),
		"avg":               aggregate(lootDecoder.nestedIntTag, "avg"),
		"constant": func(_ lootDecoder, c nbt.Compound) (registry.LootNumber, string) {
			t, msg := fieldOf(c, "value")
			if msg != "" {
				return nil, msg
			}
			v, ok := nbt.IntValue(t)
			if !ok {
				return nil, "Not a number: " + nbt.Stringify(t)
			}
			return registry.LootConstant{Value: float64(v)}, ""
		},
		"uniform": func(d lootDecoder, c nbt.Compound) (registry.LootNumber, string) {
			lo, loMsg := d.nestedInt(c, "min")
			hi, hiMsg := d.nestedInt(c, "max")
			if msg := registry.JoinFieldErrors(hiMsg, loMsg); msg != "" {
				return nil, msg
			}
			return registry.LootUniform{Min: lo, Max: hi}, ""
		},
		"binomial": func(d lootDecoder, c nbt.Compound) (registry.LootNumber, string) {
			n, nMsg := d.nestedInt(c, "n")
			p, pMsg := d.nestedFloat(c, "p")
			if msg := registry.JoinFieldErrors(pMsg, nMsg); msg != "" {
				return nil, msg
			}
			return registry.LootBinomial{N: n, P: p}, ""
		},
		"from_float": func(d lootDecoder, c nbt.Compound) (registry.LootNumber, string) {
			in, msg := d.nestedFloat(c, "input")
			if msg != "" {
				return nil, msg
			}
			return registry.LootConvert{Input: in}, ""
		},
		"weighted_list": weightedChoice(lootDecoder.nestedIntOrPartial),
		"score": func(d lootDecoder, c nbt.Compound) (registry.LootNumber, string) {
			var out registry.LootScore
			holderTag, holderMsg := fieldOf(c, "target")
			if holderMsg == "" {
				holderMsg = scoreHolder(holderTag, &out)
			}
			var objMsg string
			if objTag, msg := fieldOf(c, "score"); msg != "" {
				objMsg = msg
			} else if obj, ok := objTag.(nbt.String); ok {
				out.Objective = string(obj)
			} else {
				objMsg = "Not a string: " + nbt.Stringify(objTag)
			}
			var fallbackMsg string
			out.Fallback, fallbackMsg = fallbackOf(d, c, lootDecoder.nestedIntTag)
			if msg := registry.JoinFieldErrors(fallbackMsg, objMsg, holderMsg); msg != "" {
				return nil, msg
			}
			return out, ""
		},
		"storage": storage(lootDecoder.nestedIntTag),
	}
}

func init() {
	floatConditional, floatDispatcher := conditionalOf(lootDecoder.nestedFloatTag)
	floatTypes = providerTypes{
		"enchantment_level": func(_ lootDecoder, c nbt.Compound) (registry.LootNumber, string) {
			t, msg := fieldOf(c, "amount")
			if msg != "" {
				return nil, msg
			}
			v, msg := decodeLevelValue(t)
			if msg != "" {
				return nil, msg
			}
			return registry.LootEnchantmentLevel{Amount: v}, ""
		},
		"environment_attribute": func(_ lootDecoder, c nbt.Compound) (registry.LootNumber, string) {
			name, a, msg := envAttributeField(c)
			if msg != "" {
				return nil, msg
			}
			if !a.Float {
				return nil, name + " cannot be converted to a float"
			}
			return registry.LootEnvAttribute{Attribute: name}, ""
		},
		"conditional":       floatConditional,
		"number_dispatcher": floatDispatcher,
		"abs":               unary(lootDecoder.nestedFloat, "abs"),
		"negate":            unary(lootDecoder.nestedFloat, "negate"),
		"ceil":              unary(lootDecoder.nestedFloat, "ceil"),
		"floor":             unary(lootDecoder.nestedFloat, "floor"),
		"round":             unary(lootDecoder.nestedFloat, "round"),
		"truncate":          unary(lootDecoder.nestedFloat, "truncate"),
		"sqrt":              unary(lootDecoder.nestedFloat, "sqrt"),
		"sin":               unary(lootDecoder.nestedFloat, "sin"),
		"cos":               unary(lootDecoder.nestedFloat, "cos"),
		"sub":               binary(lootDecoder.nestedFloat, "sub", "left", "right"),
		"div":               binary(lootDecoder.nestedFloat, "div", "left", "right"),
		"mod":               binary(lootDecoder.nestedFloat, "mod", "left", "right"),
		"pow":               binary(lootDecoder.nestedFloat, "pow", "base", "exponent"),
		"add":               aggregate(lootDecoder.nestedFloatTag, "add"),
		"mul":               aggregate(lootDecoder.nestedFloatTag, "mul"),
		"max":               aggregate(lootDecoder.nestedFloatTag, "max"),
		"min":               aggregate(lootDecoder.nestedFloatTag, "min"),
		"avg":               aggregate(lootDecoder.nestedFloatTag, "avg"),
		"length":            aggregate(lootDecoder.nestedFloatTag, "length"),
		"constant": func(_ lootDecoder, c nbt.Compound) (registry.LootNumber, string) {
			t, msg := fieldOf(c, "value")
			if msg != "" {
				return nil, msg
			}
			v, ok := nbt.FloatValue(t)
			if !ok {
				return nil, "Not a number: " + nbt.Stringify(t)
			}
			return registry.LootConstant{Value: float64(v)}, ""
		},
		"uniform": func(d lootDecoder, c nbt.Compound) (registry.LootNumber, string) {
			lo, loMsg := d.nestedFloat(c, "min")
			hi, hiMsg := d.nestedFloat(c, "max")
			if msg := registry.JoinFieldErrors(hiMsg, loMsg); msg != "" {
				return nil, msg
			}
			return registry.LootUniform{Min: lo, Max: hi}, ""
		},
		"from_int": func(d lootDecoder, c nbt.Compound) (registry.LootNumber, string) {
			in, msg := d.nestedInt(c, "input")
			if msg != "" {
				return nil, msg
			}
			return registry.LootConvert{Input: in}, ""
		},
		"weighted_list": weightedChoice(lootDecoder.nestedFloatOrPartial),
		"storage":       storage(lootDecoder.nestedFloatTag),
	}
}

func JSONTag(raw []byte) (nbt.Tag, error) {
	v, err := decodeJSONValue(raw)
	if err != nil {
		return nil, err
	}
	return protocol.JSONValueTag(v)
}

func decodeJSONValue(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

func TagJSON(tag nbt.Tag) any {
	switch v := tag.(type) {
	case nbt.String:
		return string(v)
	case nbt.Byte:
		return int8(v)
	case nbt.Short:
		return int16(v)
	case nbt.Int:
		return int32(v)
	case nbt.Long:
		return int64(v)
	case nbt.Float:
		return float32(v)
	case nbt.Double:
		return float64(v)
	case nbt.List:
		out := make([]any, len(v.Items))
		for i, item := range v.Items {
			out[i] = TagJSON(item)
		}
		return out
	case nbt.Compound:
		out := make(map[string]any, len(v))
		for k, item := range v {
			out[k] = TagJSON(item)
		}
		return out
	}
	return nil
}
