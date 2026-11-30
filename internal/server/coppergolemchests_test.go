package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func copperGolemDoubleChest(t testing.TB) (*golemChests, *world.BlockEntity, *world.BlockEntity) {
	t.Helper()
	_, w := newBlockBenchServer(t, 0)
	chest := func(typ string) uint16 {
		return registry.MustState("minecraft:chest", map[string]string{"facing": "north", "type": typ})
	}
	w.SetBlock(1, 65, 1, chest("left"))
	w.SetBlock(2, 65, 1, chest("right"))
	left := w.EnsureBlockEntity(1, 65, 1, world.KindChest)
	right := w.EnsureBlockEntity(2, 65, 1, world.KindChest)
	if _, _, ok := w.ChestPair(1, 65, 1); !ok {
		t.Fatal("double chest did not resolve")
	}
	return &golemChests{w: w}, left, right
}

func TestCopperGolemDoubleChestQueries(t *testing.T) {
	c, left, right := copperGolemDoubleChest(t)
	stone := protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 1}
	modifiedStone := stone
	modifiedStone.SetMaxStackSize(16)
	dirt := protocol.ItemStack{ItemID: int32(registry.ItemDirt), Count: 1}
	for _, tc := range []struct {
		name        string
		left, right protocol.ItemStack
		empty       bool
		holdsStone  bool
	}{
		{name: "empty", empty: true},
		{name: "left half", left: stone, holdsStone: true},
		{name: "right half with modified stack", right: modifiedStone, holdsStone: true},
		{name: "absent item", right: dirt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			left.Put(26, tc.left)
			right.Put(26, tc.right)
			if empty, ok := c.ChestEmpty(1, 65, 1); empty != tc.empty || !ok {
				t.Errorf("ChestEmpty = %v, %v, want %v, true", empty, ok, tc.empty)
			}
			if holds := c.ChestHolds(1, 65, 1, stone); holds != tc.holdsStone {
				t.Errorf("ChestHolds(stone) = %v, want %v", holds, tc.holdsStone)
			}
		})
	}
	if empty, ok := c.ChestEmpty(3, 65, 1); empty || ok {
		t.Errorf("ChestEmpty at a missing chest = %v, %v, want false, false", empty, ok)
	}
	if c.ChestHolds(3, 65, 1, stone) {
		t.Error("ChestHolds at a missing chest = true, want false")
	}
}
