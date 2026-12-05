package command

import (
	"errors"
	"github.com/golem-mc/golem/internal/server/datapack"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type lootTableRef struct {
	name   string
	inline *registry.LootTable
}

func parseLootTable(text string) (lootTableRef, *ParseError) {
	if name, n, ok := readIdentifier(text); ok && n == len(text) {
		name = registry.Qualify(name)
		if !lootTableKnown(name) {
			return lootTableRef{}, &ParseError{
				Key:    lootTableNotFoundKey,
				With:   []string{name, lootTableRegistry},
				Cursor: len(text),
			}
		}
		return lootTableRef{name: name}, nil
	}
	tag, n, pe := nbt.ParseValueTag(text)
	if pe != nil {
		span := joinSelector([]Token{{Text: text}})
		return lootTableRef{}, snbtRefusal(pe, span, pe.Offset)
	}
	if n != len(text) {
		return lootTableRef{}, &ParseError{Key: "command.unknown.argument", Cursor: n}
	}
	table, msg, err := decodeLootTable(tag)
	if err != nil {
		return lootTableRef{}, weightOverflowError(err, len(text))
	}
	if msg != "" {
		return lootTableRef{}, &ParseError{Key: modifierFailedParseKey, With: []string{msg}, Cursor: len(text)}
	}
	return lootTableRef{name: inlineLootTableName, inline: &table}, nil
}

const inlineLootTableName = "minecraft:inline"

func lootTableKnown(name string) bool {
	_, ok := registry.FindLootTable(name)
	return ok
}

func decodeLootTable(tag nbt.Tag) (registry.LootTable, string, error) {
	table, err := datapack.DecodeLootTableValue(nbtJSON(tag))
	if errors.Is(err, datapack.ErrWeightOverflow) {
		return registry.LootTable{}, "", err
	}
	if err != nil {
		return registry.LootTable{}, inlineLootError(err), nil
	}
	if msg := unknownLootReference(tag); msg != "" {
		return registry.LootTable{}, msg, nil
	}
	return table, "", nil
}

func unknownLootReference(tag nbt.Tag) string {
	c, ok := tag.(nbt.Compound)
	if !ok {
		return ""
	}
	if typ, _ := c["type"].(nbt.String); registry.Qualify(string(typ)) == "minecraft:loot_table" {
		if value, ok := c["value"].(nbt.String); ok {
			if name := registry.Qualify(string(value)); !lootTableKnown(name) {
				return "Failed to parse either. First: Not a tag id; Second: Failed to parse either. First: Not a list: " +
					nbt.Stringify(value) + "; Second: Failed to get element " + name + " from registry minecraft:loot_table"
			}
		}
	}
	for _, key := range []string{"pools", "entries", "children"} {
		list, _ := c[key].(nbt.List)
		for _, e := range list.Items {
			if msg := unknownLootReference(e); msg != "" {
				return msg
			}
		}
	}
	return ""
}
