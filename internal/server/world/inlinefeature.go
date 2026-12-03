package world

import (
	"fmt"

	"github.com/golem-mc/golem/nbt"
)

// DecodeInlineFeature compiles a feature from a command's SNBT.
// vanilla: Feature.DIRECT_CODEC
func DecodeInlineFeature(tag nbt.Tag) (feature ConfiguredFeature, err error) {
	doc, ok := inlineFeatureValue(tag).(jobj)
	if !ok {
		return feature, fmt.Errorf("not a map: %s", nbt.Stringify(tag))
	}
	kind, ok := doc["type"].(string)
	if !ok {
		return feature, fmt.Errorf("expected a feature type")
	}
	// Each exposed feature needs the bounds its codec checks before placement.
	if jtype(doc) != "lake" {
		return feature, fmt.Errorf("unsupported inline feature type %q", kind)
	}
	// The worldgen compiler normally reads trusted data and panics on a bad field.
	defer func() {
		if e := recover(); e != nil {
			err = fmt.Errorf("%v", e)
		}
	}()
	return ConfiguredFeature{place: compileLake(doc)}, nil
}

// inlineFeatureValue adapts NBT to the shapes the worldgen compiler reads.
func inlineFeatureValue(tag nbt.Tag) any {
	switch v := tag.(type) {
	case nbt.Compound:
		doc := make(jobj, len(v))
		for k, value := range v {
			doc[k] = inlineFeatureValue(value)
		}
		// Noise providers seed their random source with the low bits of a long.
		if seed, ok := nbt.LongValue(v["seed"]); ok {
			doc["seed"] = seed
		}
		// NormalNoise's normalize field is a boolean or the string "legacy".
		if n, ok := nbt.NumberValue(v["normalize"]); ok {
			doc["normalize"] = n != 0
		}
		return doc
	case nbt.List:
		list := make([]any, len(v.Items))
		for i, value := range v.Items {
			list[i] = inlineFeatureValue(nbt.ListElement(value))
		}
		return list
	case nbt.IntArray:
		list := make([]any, len(v))
		for i, n := range v {
			list[i] = float64(n)
		}
		return list
	case nbt.String:
		return string(v)
	}
	if n, ok := nbt.NumberValue(tag); ok {
		return n
	}
	return nil
}
