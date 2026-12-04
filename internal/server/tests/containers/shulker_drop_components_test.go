package containers

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// vanilla: BlockLootSubProvider.createShulkerBoxDrop, ShulkerBoxBlock.playerWillDestroy
func TestShulkerBoxPlayerDropsKeepLock(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"survival", "creative"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			cfg := servertest.BlockTestConfig()
			cfg.GameMode = mode
			srv, c := servertest.Join(t, cfg, "Breaker", servertest.OpsListing(t, "Breaker"))
			servertest.HoldTicks(t, srv)
			c.MoveToGround(3.5, 64, 3.5, true)
			c.Settle()
			servertest.Setblock(t, c, 3, 64, 0, `purple_shulker_box{lock:{items:"minecraft:tripwire_hook"},CustomName:{text:"Locked box"},Items:[{Slot:0b,id:"minecraft:diamond",count:3}]}`)
			srv.GiveSlot("Breaker", player.HotbarSlot, servertest.ItemStack(t, "minecraft:netherite_pickaxe", 1))
			c.BreakBlock(3, 64, 0)
			var drop protocol.ItemStack
			servertest.CollectDropsTicks(c, srv, 100, func(stack protocol.ItemStack) bool {
				if registry.Item(stack.ItemID) != registry.ItemPurpleShulkerBox {
					return false
				}
				drop = stack
				return true
			})
			if drop.Empty() {
				t.Fatal("broken box did not send a drop")
			}
			// Locks have no network codec; inspect the server's dropped stack.
			items := srv.ItemsInDimension(world.DimensionName)
			if len(items) != 1 {
				t.Fatalf("got %d drops, want one box", len(items))
			}
			assertShulkerDropLock(t, items[0].Stack)
			if drop.CustomName == nil || drop.CustomName.Plain() != "Locked box" {
				t.Errorf("drop custom name = %v, want Locked box", drop.CustomName)
			}
			if len(drop.Container) != 1 || registry.Item(drop.Container[0].ItemID) != registry.ItemDiamond || drop.Container[0].Count != 3 {
				t.Errorf("drop contents = %+v, want three diamonds", drop.Container)
			}
		})
	}
}

func assertShulkerDropLock(t *testing.T, stack protocol.ItemStack) {
	t.Helper()
	if stack.Lock == nil || stack.Lock.Entries()["items"] != nbt.String("minecraft:tripwire_hook") {
		t.Errorf("drop lock = %v, want tripwire_hook", stack.Lock)
	}
}

func TestUnlockedShulkerBoxDropsCanBeSaved(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Saver")
	servertest.HoldTicks(t, srv)

	for _, tc := range []struct {
		name, pos, data, want string
	}{
		{"empty", "3 64 4", "", `{count: 1, id: "minecraft:white_shulker_box"}`},
		{"filled", "7 64 4", `{Items:[{Slot:0b,id:"minecraft:stone",count:2}]}`, `{components: {"minecraft:container": [{item: {count: 2, id: "minecraft:stone"}, slot: 0}]}, count: 1, id: "minecraft:white_shulker_box"}`},
	} {
		if !t.Run(tc.name, func(t *testing.T) {
			for _, block := range []string{"white_shulker_box" + tc.data, "air destroy"} {
				line := "setblock " + tc.pos + " " + block
				if out := srv.RunRconLine(line); len(out) != 1 || out[0].Translate != "commands.setblock.success" {
					t.Fatalf("%q = %+v, want success", line, out)
				}
			}
			servertest.RunTicks(t, srv, 1)

			out := srv.RunRconLine("execute positioned " + tc.pos + " run data get entity @e[type=item,limit=1,sort=nearest] Item")
			if len(out) != 1 || out[0].Translate != "commands.data.entity.query" || len(out[0].With) != 2 {
				t.Fatalf("data get Item = %+v, want %s", out, tc.want)
			}
			if got := out[0].With[1].Plain(); got != tc.want {
				t.Errorf("data get Item = %s, want %s", got, tc.want)
			}

			out = srv.RunRconLine("save-all flush")
			if len(out) != 2 || out[1].Plain() != "Saved the game" {
				t.Fatalf("save-all flush = %+v, want Saved the game", out)
			}
			servertest.RunTicks(t, srv, 3)
		}) {
			return
		}
	}
}
