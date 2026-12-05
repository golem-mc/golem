package command

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/datapack"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func init() { rules.SetComponentPatch(patchComponent) }

const (
	modifierNotFoundKey    = "argument.resource_or_id.no_such_element"
	modifierFailedParseKey = "argument.resource_or_id.failed_to_parse"
)

func parseItemModifier(text string) (registry.LootFunction, *ParseError) {
	if name, n, ok := readIdentifier(text); ok && n == len(text) {
		if fn, found := registry.FindItemModifier(registry.Qualify(name)); found {
			return fn, nil
		}
		return nil, &ParseError{
			Key:    modifierNotFoundKey,
			With:   []string{registry.Qualify(name), "minecraft:item_modifier"},
			Cursor: len(text),
		}
	}
	tag, n, pe := nbt.ParseValueTag(text)
	if pe != nil {
		span := joinSelector([]Token{{Text: text}})
		return nil, snbtRefusal(pe, span, pe.Offset)
	}
	if n != len(text) {
		return nil, &ParseError{Key: "command.unknown.argument", Cursor: n}
	}
	fn, msg, err := decodeItemModifier(tag)
	if err != nil {
		return nil, weightOverflowError(err, len(text))
	}
	if msg != "" {
		return nil, &ParseError{Key: modifierFailedParseKey, With: []string{msg}, Cursor: len(text)}
	}
	return fn, nil
}

func badComponentMessage(fn registry.LootFunction) string {
	switch f := fn.(type) {
	case registry.LootFunctionSequence:
		for _, inner := range f.Functions {
			if msg := badComponentMessage(inner); msg != "" {
				return msg
			}
		}
	case registry.LootFiltered:
		for _, inner := range []registry.LootFunction{f.OnPass, f.OnFail} {
			if inner == nil {
				continue
			}
			if msg := badComponentMessage(inner); msg != "" {
				return msg
			}
		}
	case registry.LootSetComponents:
		stone, _ := registry.ItemID("minecraft:stone")
		scratch := protocol.ItemStack{ItemID: stone}
		for _, name := range slices.Sorted(maps.Keys(f.Set)) {
			if _, known := registry.ComponentID(name); !known {
				return "Unknown registry key in ResourceKey[minecraft:root / minecraft:data_component_type]: " + name
			}
			if !applyComponent(&scratch, scratch.ItemID, name, f.Set[name]) {
				return "Failed to parse component " + name + ": " + f.Set[name]
			}
		}
	}
	return ""
}

func checkItemModifierArgument(text string) *ParseError {
	_, err := parseItemModifier(text)
	return err
}

func decodeItemModifier(tag nbt.Tag) (registry.LootFunction, string, error) {
	switch tag.(type) {
	case nbt.Compound:
		fn, err := datapack.DecodeItemModifierValue(nbtJSON(tag))
		if errors.Is(err, datapack.ErrWeightOverflow) {
			return nil, "", err
		}
		msg := ""
		if err != nil {
			msg = inlineLootError(err)
		} else if msg = badComponentMessage(fn); msg == "" {
			return fn, "", nil
		}
		return nil, "Failed to parse either. First: " + msg +
			"; Second: Failed to parse either. First: Not a string; Second: Failed to parse either. First: Not a list: " + nbt.Stringify(tag) +
			"; Second: " + msg, nil
	case nbt.List:
		fn, err := datapack.DecodeItemModifierValue(nbtJSON(tag))
		if errors.Is(err, datapack.ErrWeightOverflow) {
			return nil, "", err
		}
		if err != nil {
			return nil, inlineLootError(err), nil
		}
		if msg := badComponentMessage(fn); msg != "" {
			return nil, msg, nil
		}
		if seq, ok := fn.(registry.LootFunctionSequence); ok {
			for _, f := range seq.Functions {
				if ref, ok := f.(registry.LootFunctionReference); ok {
					if _, found := registry.FindItemModifier(ref.Name); !found {
						return nil, "Failed to get element " + ref.Name + " from registry minecraft:item_modifier", nil
					}
				}
			}
		}
		return fn, "", nil
	}
	text := nbt.Stringify(tag)
	return nil, "Failed to parse either. First: Not a map: " + text + "; Second: Not a list: " + text, nil
}

func inlineLootError(err error) string {
	if kind, ok := strings.CutPrefix(err.Error(), "function "); ok && strings.HasSuffix(kind, " is not supported by this server") {
		return "Loot function " + kind
	}
	return err.Error()
}

func nbtJSON(tag nbt.Tag) any {
	switch v := tag.(type) {
	case nbt.Compound:
		out := make(map[string]any, len(v))
		for k, e := range v {
			out[k] = nbtJSON(e)
		}
		if tag, ok := v["tag"].(nbt.Compound); ok && (out["type"] == "set_custom_data" || out["type"] == "minecraft:set_custom_data") {
			out["tag"] = nbt.Stringify(tag)
		}
		switch out["type"] {
		case "set_name", "minecraft:set_name":
			if name, ok := v["name"]; ok {
				out["name"] = name
			}
		case "set_lore", "minecraft:set_lore":
			if lore, ok := v["lore"].(nbt.List); ok {
				lines := make([]any, len(lore.Items))
				for i, e := range lore.Items {
					lines[i] = nbt.ListElement(e)
				}
				out["lore"] = lines
			}
		}
		return out
	case nbt.List:
		out := make([]any, len(v.Items))
		for i, e := range v.Items {
			out[i] = nbtJSON(nbt.ListElement(e))
		}
		return out
	case nbt.IntArray:
		return numbersJSON(v)
	case nbt.ByteArray:
		signed := make([]int8, len(v))
		for i, e := range v {
			signed[i] = int8(e)
		}
		return numbersJSON(signed)
	case nbt.LongArray:
		return numbersJSON(v)
	case nbt.String:
		return string(v)
	case nbt.Byte:
		if v == 0 || v == 1 {
			return v == 1
		}
	case nbt.Long:
		return json.Number(strconv.FormatInt(int64(v), 10))
	}
	if f, ok := nbt.NumberValue(tag); ok {
		return json.Number(strconv.FormatFloat(f, 'g', -1, 64))
	}
	return nbt.Stringify(tag)
}

func numbersJSON[T int8 | int32 | int64](values []T) []any {
	out := make([]any, len(values))
	for i, e := range values {
		out[i] = json.Number(strconv.FormatInt(int64(e), 10))
	}
	return out
}

func patchComponent(stack *protocol.ItemStack, name, value string, remove bool) bool {
	if component, kept := protocol.RemovableType(name); kept && remove {
		if registry.ItemHasComponentDefault(stack.ItemID, name) {
			return stack.Remove(component)
		}
		stack.ResetComponent(component)
		return true
	}
	switch name {
	case "minecraft:damage":
		stack.Damage = 0
	case "minecraft:unbreakable":
		stack.Unbreakable = false
	case "minecraft:custom_name":
		stack.CustomName = nil
	case "minecraft:enchantments":
		if remove {
			stack.SetEnchantments(false, nil)
		}
	case "minecraft:stored_enchantments":
		if remove {
			stack.SetEnchantments(true, nil)
		}
	case "minecraft:repair_cost":
		stack.RepairCost = 0
	case "minecraft:enchantment_glint_override":
		stack.GlintOverride = protocol.GlintUnset
	default:
		if remove {
			return false
		}
	}
	component, _ := registry.ComponentID(name)
	if remove {
		stack.ForgetPatch(component)
		return true
	}
	stack.NotePatch(component)
	if !applyComponent(stack, stack.ItemID, name, value) {
		return false
	}
	present := true
	switch component {
	case protocol.DataComponentDamage:
		present = stack.Damage > 0
	case protocol.DataComponentRepairCost:
		present = stack.RepairCost > 0
	case protocol.DataComponentEnchantmentGlintOverride:
		present = stack.GlintOverride != protocol.GlintUnset
	case protocol.DataComponentEnchantments:
		present = len(stack.Enchantments) > 0
	case protocol.DataComponentStoredEnchantments:
		present = len(stack.StoredEnchantments) > 0
	}
	if !present {
		stack.ForgetPatch(component)
	}
	return true
}
