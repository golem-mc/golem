package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

// BenchmarkBrewingFuelLoad measures the tick that consumes a fuel item.
func BenchmarkBrewingFuelLoad(b *testing.B) {
	powder := protocol.ItemStack{ItemID: int32(registry.ItemBlazePowder), Count: 2}
	honey := protocol.ItemStack{ItemID: int32(registry.ItemHoneyBottle), Count: 2}
	honey.SetBrewingFuel(protocol.FuelComponent{Count: 3, Speed: 1})
	lastHoney := honey
	lastHoney.Count = 1

	for _, tc := range []struct {
		name string
		fuel protocol.ItemStack
	}{{"blaze_powder", powder}, {"last_honey_bottle", lastHoney}, {"stacked_honey_bottles", honey}} {
		b.Run(tc.name, func(b *testing.B) {
			be := &world.BlockEntity{
				Kind:           world.KindBrewingStand,
				Slots:          make([]protocol.ItemStack, 5),
				BrewingBottles: &[3]bool{},
			}
			b.ReportAllocs()
			for b.Loop() {
				be.Fuel = 0
				be.Slots[4] = tc.fuel
				var step brewingStep
				step.advance(be)
			}
		})
	}
}
