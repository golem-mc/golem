package containers

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: BrewingStandBlockEntity.serverTick
func TestBrewingStandReturnsFuelRemainders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		count int32
	}{
		{"last bottle", 1},
		{"stacked bottles", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())
			placeBrewingStand(t, srv, w)
			w.UseBlock(4, 64, 0)
			w.ExpectContainerOpenType(protocol.MenuBrewingStand, protocol.BlockEntityBrewingStand, 4, 64, 0)

			fuel := servertest.ItemStack(t, "minecraft:honey_bottle", tc.count)
			fuel.SetBrewingFuel(protocol.FuelComponent{Count: 3, Speed: 1})
			fuel.SetItemName(protocol.Text{Text: "Brewing honey"})
			w.SetCreativeSlot(36, fuel)
			const hotbar, fuelSlot = 5 + 27, 4
			w.Click(hotbar, 0, protocol.ClickModePickup)
			w.ExpectClickResult(map[int16]protocol.ItemStack{hotbar: {}}, fuel)
			w.Click(fuelSlot, 0, protocol.ClickModePickup)
			w.ExpectClickResult(map[int16]protocol.ItemStack{fuelSlot: fuel}, protocol.ItemStack{})

			servertest.TickBlockEntitiesByHand(srv, 1)
			if _, uses, ok := srv.BrewingAt(4, 64, 0); !ok || uses != 3 {
				t.Fatalf("brewing stand fuel = %d, present = %t, want three uses", uses, ok)
			}
			bottle := servertest.ItemStack(t, "minecraft:glass_bottle", 1)
			want := bottle
			if tc.count > 1 {
				want = fuel
				want.Count--
			}
			slots := srv.InventoryAt(4, 64, 0)
			if len(slots) != 5 {
				t.Fatalf("brewing stand has %d slots, want five", len(slots))
			}
			if got := slots[fuelSlot]; !got.Equal(want) {
				t.Errorf("fuel slot = %+v, want %+v", got, want)
			}
			if tc.count == 1 {
				servertest.ExpectNoDroppedItems(t, srv)
			} else if drop := servertest.ExpectOneDroppedItem(t, srv, "minecraft:glass_bottle"); !drop.Stack.Equal(bottle) {
				t.Errorf("dropped stack = %+v, want %+v", drop.Stack, bottle)
			}
		})
	}
}
