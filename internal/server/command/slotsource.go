package command

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/datapack"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func parseSlotSource(text string) (registry.SlotSource, string, *ParseError) {
	if _, known := itemSlotIDs[text]; known {
		return registry.SlotRangeSource{Source: "container", Slots: text}, text, nil
	}
	if name, n, ok := readIdentifierNonEmpty(text); ok {
		qualified := registry.Qualify(name)
		if source, found := registry.FindSlotSource(qualified); found {
			if n < len(text) {
				return nil, "", &ParseError{Key: keyExpectedSeparator, Cursor: n}
			}
			return source, qualified, nil
		}
		return nil, "", &ParseError{
			Key:    modifierNotFoundKey,
			With:   []string{qualified, "minecraft:slot_source"},
			Cursor: n,
		}
	}
	if text == "" || (text[0] != '{' && text[0] != '[') {
		return nil, "", &ParseError{Key: slotUnknownKey, With: []string{text}, Cursor: len(text)}
	}
	tag, n, pe := nbt.ParseValueTag(text)
	if pe != nil {
		return nil, "", snbtRefusal(pe, joinSelector([]Token{{Text: text}}), pe.Offset)
	}
	if n != len(text) {
		return nil, "", &ParseError{Key: "command.unknown.argument", Cursor: n}
	}
	source, err := datapack.DecodeSlotSourceValue(nbtJSON(tag))
	if err != nil {
		return nil, "", &ParseError{Key: modifierFailedParseKey, With: []string{err.Error()}, Cursor: len(text)}
	}
	return source, "", nil
}

func checkSlotSourceArgument(text string) *ParseError {
	_, _, err := parseSlotSource(text)
	return err
}

func slotSourceCollection(src Source, source registry.SlotSource, container func(name string) []rules.SlotAccess) rules.SlotCollection {
	ctx := rules.LootContext{ContainerSlots: container}
	if self := src.SelfEntity(); self != nil && rules.SlotSourceReadsEntity(source) {
		ctx.This = lootEntityOf(self)
	}
	return rules.SlotSourceCollection(source, &ctx)
}

func entitySlotAccess(e Entity, name string, readOnly bool) []rules.SlotAccess {
	slots, _ := itemSlots(name)
	var out []rules.SlotAccess
	for _, id := range slots {
		if _, ok := e.ItemIn(id); ok {
			slot := id
			get := func() protocol.ItemStack {
				stack, _ := e.ItemIn(slot)
				return stack
			}
			if readOnly {
				out = append(out, rules.SlotAccess{Get: get})
				continue
			}
			out = append(out, rules.SlotAccess{
				Get: get,
				Set: func(stack protocol.ItemStack) bool {
					return e.SetItemIn(slot, stack)
				},
			})
		}
	}
	return out
}

func blockSlotAccess(src Source, x, y, z int32, size int, name string, readOnly bool) []rules.SlotAccess {
	slots, _ := itemSlots(name)
	var out []rules.SlotAccess
	for _, id := range slots {
		if int(id) >= 0 && int(id) < size {
			slot := int(id)
			get := func() protocol.ItemStack {
				return src.ItemInContainerAt(x, y, z, slot)
			}
			if readOnly {
				out = append(out, rules.SlotAccess{Get: get})
				continue
			}
			out = append(out, rules.SlotAccess{
				Get: get,
				Set: func(stack protocol.ItemStack) bool {
					src.SetItemInContainerAt(x, y, z, slot, stack)
					return true
				},
				Update: func(stack protocol.ItemStack) {
					src.UpdateItemInContainerAt(x, y, z, slot, stack)
				},
			})
		}
	}
	return out
}
