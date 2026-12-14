package items

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestAGivenUseCooldownStartsOnRelease(t *testing.T) {
	t.Parallel()
	for _, item := range []string{"bow", "crossbow", "trident", "spyglass"} {
		t.Run(item, func(t *testing.T) {
			t.Parallel()
			const name = "Archer"
			srv, c, _ := servertest.JoinAs(t, servertest.BowTestConfig(), name, servertest.OpsListing(t, name))
			giveHeld(t, srv, c, name, item+`[use_cooldown={seconds:1}]`)
			srv.GiveSlot(name, player.HotbarSlot+1, protocol.ItemStack{ItemID: int32(registry.ItemArrow), Count: 5})
			servertest.HoldTicks(t, srv)
			servertest.UseHeld(c, -90, 0)
			c.ExpectNoneWithinTicks(srv, 30, isUseCooldown)
			c.ReleaseUseItem()
			expectUseCooldown(t, srv, c, "minecraft:"+item, 20)
			servertest.UseHeld(c, -90, 0)
			c.ExpectNoneWithinTicks(srv, 1, isUseCooldown)
			if srv.BowTicks(name) != 0 {
				t.Fatal("another use started inside the cooldown")
			}
			if item == "crossbow" && len(srv.InventorySlot(name, player.HotbarSlot).ChargedProjectiles()) == 0 {
				t.Fatal("the loaded crossbow fired inside the cooldown")
			}
		})
	}
}

func isUseCooldown(id int32, _ []byte) bool { return id == protocol.IDPlayCooldown }

func expectUseCooldown(t *testing.T, srv *server.Server, c *servertest.Client, group string, ticks int32) {
	t.Helper()
	if !c.ReadTicks(srv, 2, func(id int32, data []byte) bool {
		if !isUseCooldown(id, data) {
			return false
		}
		r := protocol.NewReader(data)
		gotGroup, gotTicks := r.ReadString(256), r.ReadVarInt()
		if r.Err() != nil || gotGroup != group || gotTicks != ticks {
			t.Fatalf("Set Cooldown = %q %d (%v), want %q %d", gotGroup, gotTicks, r.Err(), group, ticks)
		}
		return true
	}) {
		t.Fatalf("no Set Cooldown for %s", group)
	}
}

func TestUsingAnItemOnABlockStartsItsCooldown(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode, item, count string
		block             registry.Block
	}{
		{"survival", "stone", " 2", registry.BlockStone},
		{"creative", "stone", "", registry.BlockStone},
		{"survival", "flint_and_steel", "", registry.BlockFire},
	} {
		t.Run(tc.mode+"/"+tc.item, func(t *testing.T) {
			const name = "Builder"
			cfg := servertest.SurvivalTestConfig()
			cfg.GameMode = tc.mode
			srv, c := servertest.Join(t, cfg, name, servertest.OpsListing(t, name))
			stack := giveHeld(t, srv, c, name, tc.item+`[use_cooldown={seconds:5},use_remainder={id:"stick"}]`+tc.count)
			servertest.HoldTicks(t, srv)
			c.PlaceBlock(2, 63, 0, protocol.FaceEast)
			c.UseBlock(2, 63, 0)
			expectUseCooldown(t, srv, c, "minecraft:"+tc.item, 100)
			if got := registry.BlockOf(srv.BlockAt(2, 64, 0)); got != tc.block {
				t.Fatalf("first use placed %v, want %v", got, tc.block)
			}
			c.UseBlock(3, 63, 0)
			srv.SetBlock(2, 64, 1, registry.BlockLever.DefaultState())
			c.UseBlock(2, 64, 1)
			c.Settle()
			if got := registry.BlockOf(srv.BlockAt(3, 64, 0)); got != registry.BlockAir {
				t.Errorf("second use placed %v during cooldown", got)
			}
			if !registry.StateBool(srv.BlockAt(2, 64, 1), registry.PropPowered) {
				t.Error("lever did not switch on during cooldown")
			}
			if got := srv.InventorySlot(name, player.HotbarSlot); got.ItemID != stack.ItemID || got.Count != 1 {
				t.Errorf("hand after use = %v x %d, want one %s", registry.Item(got.ItemID), got.Count, tc.item)
			}
			extra := srv.InventorySlot(name, player.HotbarSlot+1)
			if stack.Count > 1 {
				if extra.ItemID != int32(registry.ItemStick) || extra.Count != 1 {
					t.Errorf("extra remainder = %v x %d, want one stick", registry.Item(extra.ItemID), extra.Count)
				}
			} else if !extra.Empty() {
				t.Errorf("using an item without spending it gave an extra %v", registry.Item(extra.ItemID))
			}
		})
	}
}

func TestEatingABlockWhenPlacementFails(t *testing.T) {
	t.Parallel()
	t.Run("instant", func(t *testing.T) {
		t.Parallel()
		srv, c := consumableWorld(t, `stone[consumable={consume_seconds:0},use_cooldown={seconds:5},use_remainder={id:"stick"}] 2`)
		pos := srv.PlayerPosition("Eater")
		x, y, z := rules.BlockOf(pos.X), rules.BlockOf(pos.Y), rules.BlockOf(pos.Z)
		srv.SetBlock(x, y-1, z, registry.BlockStone.DefaultState())
		c.UseBlock(x, y-1, z)
		expectUseCooldown(t, srv, c, "minecraft:stone", 100)
		c.ExpectNoneWithinTicks(srv, 1, isUseCooldown)
		if got := srv.InventorySlot("Eater", player.HotbarSlot); registry.Item(got.ItemID) != registry.ItemStone || got.Count != 1 {
			t.Errorf("hand after eating = %v x %d, want one stone", registry.Item(got.ItemID), got.Count)
		}
		if got := srv.InventorySlot("Eater", player.HotbarSlot+1); registry.Item(got.ItemID) != registry.ItemStick || got.Count != 1 {
			t.Errorf("remainder = %v x %d, want one stick", registry.Item(got.ItemID), got.Count)
		}
	})
	t.Run("build limit", func(t *testing.T) {
		t.Parallel()
		srv, c := consumableWorld(t, `stone[consumable={}]`)
		pos := srv.PlayerPosition("Eater")
		x, z := rules.BlockOf(pos.X), rules.BlockOf(pos.Z)
		srv.SetBlock(x, 319, z, registry.BlockStone.DefaultState())
		c.FacePlayer(float64(x)+0.5, 320, float64(z)+0.5, 0, 90)
		c.PlaceBlock(x, 319, z, protocol.FaceTop)
		c.ExpectNoneWithinTicks(srv, 2, func(id int32, _ []byte) bool {
			return id == protocol.IDPlaySystemChat
		})
		if !c.ReadTicks(srv, 40, func(id int32, data []byte) bool {
			return id == protocol.IDPlayEntityEvent && len(data) == 5 && data[4] == protocol.EntityStatusUseFinished
		}) {
			t.Fatal("timed meal did not finish after clicking the build limit")
		}
	})
}

func TestStartingABundleUseDoesNotTriggerImmediateCooldown(t *testing.T) {
	t.Parallel()
	const name = "Holder"
	srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), name, servertest.OpsListing(t, name))
	giveHeld(t, srv, c, name, `bundle[use_cooldown={seconds:5}]`)
	servertest.HoldTicks(t, srv)
	c.UseItemRightClicks(protocol.HandMain)
	c.ExpectNoneWithinTicks(srv, 5, isUseCooldown)
	if srv.BowTicks(name) <= 0 {
		t.Fatalf("bundle held-use ticks = %d, want > 0", srv.BowTicks(name))
	}
}
