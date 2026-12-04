package containers

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

func TestAHopperAndHopperMinecartCutAnOversizedItemToTheStackMaximum(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Tester")
	servertest.HoldTicks(t, srv)
	servertest.CartRails(t, srv, 3, 6)
	if !srv.PlaceContainer(10, 64, 0, "minecraft:hopper") {
		t.Fatal("no hopper")
	}
	srv.RunLine("summon minecraft:hopper_minecart 4.5 64.0625 1.5")
	var id int32
	for _, cart := range srv.MinecartsInDimension(world.DimensionName) {
		id = cart.ID
	}
	if id == 0 {
		t.Fatal("no cart")
	}
	srv.SpawnItemEntityDelay(10.5, 65.5, 0.5, "minecraft:stone", 70, 0)
	srv.SpawnItemEntityDelay(4.5, 64.6, 1.5, "minecraft:stone", 70, 0)
	servertest.RunTicks(t, srv, 1)
	stone := servertest.ItemStack(t, "minecraft:stone", 64)
	slots := srv.InventoryAt(10, 64, 0)
	if len(slots) != 5 || !slots[0].Equal(stone) {
		t.Fatalf("hopper slots = %v, want 64 stone in slot 0", slots)
	}
	for i := 1; i < len(slots); i++ {
		if slots[i].Count != 0 {
			t.Fatalf("hopper slot %d = %v, want empty", i, slots[i])
		}
	}
	if got := srv.MinecartCargoAt(id, 0); !got.Equal(stone) {
		t.Fatalf("cart slot 0 = %v, want 64 stone", got)
	}
	for i := 1; i < 5; i++ {
		if got := srv.MinecartCargoAt(id, i); got.Count != 0 {
			t.Fatalf("cart slot %d = %v, want empty", i, got)
		}
	}
	if n := srv.ItemCount(); n != 0 {
		t.Fatalf("%d item entities remain, want none", n)
	}
}
