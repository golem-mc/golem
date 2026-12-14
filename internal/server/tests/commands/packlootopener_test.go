package commands

import (
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const openerTable = `{"pools":[` +
	`{"rolls":1,"condition":{"type":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:entity_type":"minecraft:player"}},` +
	`"entries":[{"type":"minecraft:item","name":"minecraft:diamond"}]},` +
	`{"rolls":0,"bonus_rolls":1,"entries":[{"type":"minecraft:item","name":"minecraft:emerald"}]},` +
	`{"rolls":1,"entries":[{"type":"minecraft:item","name":"minecraft:stick","quality":-1},` +
	`{"type":"minecraft:item","name":"minecraft:gold_ingot","quality":1}]}]}`

func lootCounts(stacks []protocol.ItemStack) map[string]int32 {
	got := map[string]int32{}
	for _, s := range stacks {
		if s.Empty() {
			continue
		}
		name, _ := registry.ItemName(s.ItemID)
		got[name] += s.Count
	}
	return got
}

func wantOpenerLoot(t *testing.T, what string, got map[string]int32) {
	t.Helper()
	if got["minecraft:diamond"] != 1 || got["minecraft:emerald"] != 3 || got["minecraft:gold_ingot"] != 1 || len(got) != 3 {
		t.Errorf("%s holds %v, want a diamond (THIS is the player), 3 emeralds (luck 3 bonus rolls) and a gold ingot (quality)", what, got)
	}
}

func TestContainerLootRollsForTheOpeningPlayer(t *testing.T) {
	t.Cleanup(func() { registry.ApplyPackLoot(nil, nil, nil) })
	cfg := packWorld(t)
	writeFile(t, filepath.Join(cfg.LevelName, "datapacks", "a", "data", "pk", "loot_table", "opener.json"), openerTable)
	srv, c := servertest.Dial(t, cfg, servertest.OpsListing(t, "Testificate"))
	w := servertest.WindowedOf(t, "Testificate", c)
	defer w.Disconnect()
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()

	c.ChatCommand("effect give @s minecraft:luck 600 2")
	c.Settle()
	servertest.RunTicks(t, srv, 1)
	servertest.Setblock(t, c, 2, 64, 0, `minecraft:chest{LootTable:"pk:opener"}`)
	w.UseBlock(2, 64, 0)
	slots := w.ExpectContainerOpen(protocol.MenuGeneric9x3, true, 2, 64, 0)
	wantOpenerLoot(t, "the opened chest", lootCounts(slots[:27]))
	w.CloseWindow()

	servertest.Setblock(t, c, 0, 64, 2, `minecraft:shulker_box{LootTable:"pk:opener"}`)
	c.ChatCommand(`item replace entity @s hotbar.0 with minecraft:netherite_pickaxe[minecraft:enchantments={"minecraft:efficiency":5}]`)
	c.Settle()
	c.BreakBlock(0, 64, 2)
	var box []protocol.ItemStack
	servertest.UntilTicks(t, srv, 40, "the broken shulker box's drop", func() bool {
		for _, it := range srv.ItemsInDimension(world.DimensionName) {
			if it.Item == "minecraft:shulker_box" {
				box = it.Stack.Container
				return true
			}
		}
		return false
	})
	wantOpenerLoot(t, "the broken shulker box", lootCounts(box))
}

const locationTable = `{"pools":[{"rolls":1,"entries":[{"type":"minecraft:alternatives","children":[` +
	`{"type":"minecraft:item","name":"minecraft:emerald","condition":{"type":"minecraft:all_of","terms":[` +
	`{"type":"minecraft:location_check","predicate":{"position":{"x":{"min":200.4,"max":200.6},"y":{"min":64.4,"max":64.6}},"block":{"blocks":"minecraft:chest"}}},` +
	`{"type":"minecraft:location_check","offsetX":1,"predicate":{"block":{"blocks":"minecraft:gold_block"}}}]}},` +
	`{"type":"minecraft:item","name":"minecraft:stick"}]}]}]}`

func TestContainerLootChecksLocationAtContainer(t *testing.T) {
	t.Cleanup(func() { registry.ApplyPackLoot(nil, nil, nil) })
	cfg := packWorld(t)
	cfg.ViewDistance = 2
	writeFile(t, filepath.Join(cfg.LevelName, "datapacks", "a", "data", "pk", "loot_table", "location.json"), locationTable)
	srv, c := servertest.Dial(t, cfg, servertest.OpsListing(t, "Testificate"))
	servertest.HoldTicks(t, srv)
	w := servertest.WindowedOf(t, "Testificate", c)
	defer w.Disconnect()
	c.ChatCommand("tp @s 200.5 64 202.5")
	servertest.ExpectTeleport(t, c)
	c.Settle()
	servertest.RunTicks(t, srv, 1)
	c.Settle()

	servertest.Setblock(t, c, 201, 64, 200, "minecraft:gold_block")
	servertest.Setblock(t, c, 200, 64, 200, `minecraft:chest{LootTable:"pk:location",LootTableSeed:7L}`)
	w.UseBlock(200, 64, 200)
	slots := w.ExpectContainerOpen(protocol.MenuGeneric9x3, true, 200, 64, 200)
	if got := lootCounts(slots[:27]); got["minecraft:emerald"] != 1 || len(got) != 1 {
		t.Fatalf("matching chest holds %v, want 1 emerald", got)
	}
	w.CloseWindow()

	servertest.Setblock(t, c, 200, 64, 204, `minecraft:chest{LootTable:"pk:location",LootTableSeed:7L}`)
	w.UseBlock(200, 64, 204)
	slots = w.ExpectContainerOpen(protocol.MenuGeneric9x3, true, 200, 64, 204)
	if got := lootCounts(slots[:27]); got["minecraft:stick"] != 1 || len(got) != 1 {
		t.Fatalf("non-matching chest holds %v, want 1 stick fallback", got)
	}
}
