package redstone

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func TestPistonsPopLeavesBudsAndShulkerBoxes(t *testing.T) {
	t.Parallel()
	srv, actor := servertest.Join(t, servertest.BlockTestConfig(), "Actor", servertest.OpsListing(t, "Actor"))
	servertest.HoldTicks(t, srv)

	targets := []string{"oak_leaves", "small_amethyst_bud[facing=up]", "shulker_box"}
	for i, block := range targets {
		z := int32(i * 4)
		servertest.Setblock(t, actor, 2, 64, z, "piston[facing=east]")
		servertest.Setblock(t, actor, 3, 64, z, block)
	}
	actor.ChatCommand("data merge block 3 64 8 {Items:[{Slot:0b,id:\"minecraft:diamond\",count:1}]}")
	actor.Settle()
	for i := range targets {
		servertest.Setblock(t, actor, 1, 64, int32(i*4), "redstone_block")
	}
	servertest.AwaitTicks(t, srv, 3)
	actor.Settle()

	for i := range targets {
		z := int32(i * 4)
		name, props := servertest.StateProps(srv.BlockAt(2, 64, z))
		if name != "minecraft:piston" || props["extended"] != "true" {
			t.Errorf("piston %d is %s %v, want extended", i, name, props)
		}
		if got := srv.BlockAt(4, 64, z); got != 0 {
			n, _ := servertest.StateProps(got)
			t.Errorf("cell past the head %d holds %s, want air (nothing pushed)", i, n)
		}
		if got := srv.BlockAt(3, 64, z); got == 0 {
			t.Errorf("head cell %d is air", i)
		}
	}

	box := servertest.ItemIDOrDie(t, "minecraft:shulker_box")
	bud := servertest.ItemIDOrDie(t, "minecraft:small_amethyst_bud")
	diamond := servertest.ItemIDOrDie(t, "minecraft:diamond")
	var boxes int
	for _, it := range srv.ItemsInDimension("minecraft:overworld") {
		switch it.Stack.ItemID {
		case bud:
			t.Errorf("small amethyst bud dropped without silk touch")
		case box:
			boxes++
			if len(it.Stack.Container) != 1 || it.Stack.Container[0].ItemID != diamond {
				t.Errorf("popped shulker box container = %+v, want the diamond", it.Stack.Container)
			}
			if it.Z < 7 || it.Z > 9 {
				t.Errorf("box lies at z %v, want near its cell", it.Z)
			}
		}
	}
	if boxes != 1 {
		t.Errorf("%d shulker boxes dropped, want one", boxes)
	}
}

func TestPistonBreaksFilledDecoratedPot(t *testing.T) {
	for _, tc := range []struct{ name, lootTable, contents string }{
		{"inserted item", "", "minecraft:diamond"},
		{"unopened loot", `,LootTable:"test:piston_pot",LootTableSeed:42L`, "minecraft:emerald_block"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := servertest.BlockTestConfig()
			if tc.lootTable != "" {
				t.Cleanup(func() { registry.ApplyPackLoot(nil, nil, nil) })
				cfg.LevelName = t.TempDir()
				servertest.WritePackFile(t, cfg, "pot", "test/loot_table/piston_pot.json", `{
					"pools": [{"rolls": 1, "entries": [{"type": "minecraft:alternatives", "children": [
						{"type": "minecraft:item", "name": "minecraft:emerald_block", "condition":
							{"type": "minecraft:location_check", "predicate": {"block": {"blocks": "minecraft:air"}}}},
						{"type": "minecraft:item", "name": "minecraft:gold_block"}
					]}]}]
				}`)
			}
			srv, c := servertest.Join(t, cfg, "Actor", servertest.OpsListing(t, "Actor"))
			servertest.HoldTicks(t, srv)
			standAtScene(c)
			servertest.Setblock(t, c, 2, 64, 4, "piston[facing=east]")
			servertest.Setblock(t, c, 3, 64, 4, `decorated_pot{sherds:{back:{id:"minecraft:angler_pottery_sherd"}}`+tc.lootTable+"}")
			if tc.lootTable == "" {
				c.SetCreativeSlot(player.HotbarSlot, servertest.ItemStack(t, tc.contents, 1))
				c.UseBlock(3, 64, 4)
				c.Settle()
			}
			srv.SetBlock(4, 64, 4, registry.BlockSculkSensor.DefaultState())
			servertest.Setblock(t, c, 1, 64, 4, "redstone_block")
			servertest.RunTicks(t, srv, 4)

			drops := srv.ItemsInDimension(world.DimensionName)
			for _, item := range []string{"minecraft:decorated_pot", tc.contents} {
				if got := countDropped(drops, item); got != 1 {
					t.Errorf("piston dropped %d of %s, want 1", got, item)
				}
			}
			for _, drop := range drops {
				if drop.Item == "minecraft:decorated_pot" {
					sides, ok := drop.Stack.PotDecorationsOf()
					if !ok || sides[0].ItemID != int32(registry.ItemAnglerPotterySherd) {
						t.Error("dropped pot lost its angler sherd")
					}
				}
			}
			if got := sensorFrequency(t, srv); got != 12 {
				t.Errorf("sensor frequency = %d, want 12 for block_destroy", got)
			}
		})
	}
}
