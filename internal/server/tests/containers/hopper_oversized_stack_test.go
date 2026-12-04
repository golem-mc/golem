package containers

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

// vanilla: HopperBlockEntity.tryMoveInItem, BaseContainerBlockEntity.setItem limitSize
func TestAHopperCutsAnOversizedItemToTheStackMaximum(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Tester", servertest.OpsListing(t, "Tester"))
	servertest.HoldTicks(t, srv)
	c.ChatCommand("setblock 4 64 0 minecraft:hopper[facing=down]")
	c.ExpectCommandFeedback("commands.setblock.success", "4", "64", "0")
	servertest.RunTicks(t, srv, 1)
	srv.SpawnItemEntityDelay(4.5, 65.5, 0.5, "minecraft:stone", 70, 0)
	servertest.RunTicks(t, srv, 1)
	if slots := srv.InventoryAt(4, 64, 0); len(slots) != 5 || !slots[0].Equal(servertest.ItemStack(t, "minecraft:stone", 64)) {
		t.Fatalf("hopper slots = %v, want 64 stone in slot 0", slots)
	}
	if n := srv.ItemCount(); n != 0 {
		t.Fatalf("%d item entities remain, want none", n)
	}
}

func TestAHopperMinecartCutsAnOversizedItemToTheStackMaximum(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.OpenWindowed(t, servertest.BlockTestConfig())
	servertest.HoldTicks(t, srv)
	servertest.CartRails(t, srv, 3, 6)
	srv.RunLine("summon minecraft:hopper_minecart 4.5 64.0625 1.5")
	var id int32
	for _, cart := range srv.MinecartsInDimension(world.DimensionName) {
		id = cart.ID
	}
	if id == 0 {
		t.Fatal("no cart")
	}
	srv.SpawnItemEntityDelay(4.5, 64.6, 1.5, "minecraft:stone", 70, 0)
	servertest.RunTicks(t, srv, 1)
	if got := srv.MinecartCargoAt(id, 0); !got.Equal(servertest.ItemStack(t, "minecraft:stone", 64)) {
		t.Fatalf("cart slot 0 = %v, want 64 stone", got)
	}
	if n := srv.ItemCount(); n != 0 {
		t.Fatalf("%d item entities remain, want none", n)
	}
}
