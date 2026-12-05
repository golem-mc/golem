package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
)

// A number key or F on the crafting result crafts into the empty slot the
// key names, the take spending the grid and handing back the remainders; a
// slot that is occupied leaves the click doing nothing.
// vanilla: AbstractContainerMenu.doClick SWAP

func TestSwapKeyOnTheCraftingResult(t *testing.T) {
	t.Parallel()
	type slot struct {
		index int
		stack protocol.ItemStack
	}
	planks := servertest.ItemStack(t, "minecraft:oak_planks", 4)
	log := servertest.ItemStack(t, "minecraft:oak_log", 1)
	dirt := servertest.ItemStack(t, "minecraft:dirt", 1)
	tests := []struct {
		name      string
		hotbar    protocol.ItemStack
		button    int8
		want      map[int16]protocol.ItemStack
		inventory []slot
	}{
		{"number key into an empty hotbar slot", protocol.ItemStack{}, 0,
			map[int16]protocol.ItemStack{0: {}, 1: {}, 36: planks}, []slot{{player.HotbarSlot, planks}}},
		{"F into the off-hand", protocol.ItemStack{}, 40,
			map[int16]protocol.ItemStack{0: {}, 1: {}, 45: planks}, nil},
		{"number key needs an empty slot", dirt, 0,
			map[int16]protocol.ItemStack{}, []slot{{1, log}, {player.HotbarSlot, dirt}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

			srv.GiveSlot("Testificate", 9, log)
			if !tc.hotbar.Empty() {
				srv.GiveSlot("Testificate", player.HotbarSlot, tc.hotbar)
			}
			w.Drain()
			w.PutInGrid(9, 1)

			w.Click(0, tc.button, protocol.ClickModeSwap)
			w.ExpectClickResult(tc.want, protocol.ItemStack{})
			for _, s := range tc.inventory {
				if got := srv.InventorySlot("Testificate", s.index); !got.Equal(s.stack) {
					t.Errorf("inventory slot %d = %+v, want %+v", s.index, got, s.stack)
				}
			}
		})
	}
}

// swapOnATableResult sets a crafting table's grid to one log and presses
// button on the result.
func swapOnATableResult(t *testing.T, button int8) (*server.Server, *servertest.WindowedClient) {
	t.Helper()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:crafting_table", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpen(protocol.MenuCrafting, false, 0, 0, 0)

	srv.GiveSlot("Testificate", player.HotbarSlot, servertest.ItemStack(t, "minecraft:oak_log", 1))
	w.Click(37, 0, protocol.ClickModePickup)
	w.SettleTrackingState()
	w.Click(1, 1, protocol.ClickModePickup)
	w.SettleTrackingState()

	w.Click(0, button, protocol.ClickModeSwap)
	return srv, w
}
