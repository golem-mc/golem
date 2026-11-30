package server

import (
	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/inventory"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

// BenchmarkSparseChestPull measures a hopper pulling one item from a double
// chest holding a single stack, in slot 0 or slot 53.
func BenchmarkSparseChestPull(b *testing.B) {
	id, _ := registry.ItemID("minecraft:stone")
	for _, slot := range []int{0, 53} {
		b.Run("slot"+strconv.Itoa(slot), func(b *testing.B) {
			newChest := func() *world.BlockEntity {
				return &world.BlockEntity{Kind: world.KindChest, Slots: make([]protocol.ItemStack, 27)}
			}
			src := inventory.Pair[blockEntitySlots]{
				First:  blockEntitySlots{be: newChest(), kind: windowChest},
				Second: blockEntitySlots{be: newChest(), kind: windowChest},
			}
			hopper := blockEntitySlots{
				be:   &world.BlockEntity{Kind: world.KindHopper, Slots: make([]protocol.ItemStack, 5)},
				kind: inventory.KindHopper,
			}
			src.Put(slot, protocol.ItemStack{ItemID: id, Count: 32})
			hopper.Put(0, protocol.ItemStack{ItemID: id, Count: 2})
			b.ReportAllocs()
			for b.Loop() {
				moved, intoEmpty := inventory.Suck(src, hopper)
				if !moved || intoEmpty {
					b.Fatal("pull failed")
				}
				src.AdjustCount(slot, 1)
				hopper.AdjustCount(0, -1)
			}
		})
	}
}
