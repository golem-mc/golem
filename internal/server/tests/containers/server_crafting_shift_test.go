package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

// The shift-click on a crafting result: where the craft's output goes is
// what the client predicts as it clicks, and a prediction the server answers
// differently makes the item appear in one slot and jump to another. The
// vanilla menus' quick-move walks the player's things from their far end -
// the hotbar's rightmost slot, then the main rows bottom up - merging into
// the partial stacks it passes first and taking the first empty slot after
// them, and repeats the whole move for as long as the grid keeps being worth
// the same craft. The tests here pin that walk through a real connection,
// slot for slot.

func TestShiftClickCraft(t *testing.T) {
	t.Parallel()
	empty := protocol.ItemStack{}
	tests := []struct {
		name string
		logs int32
		full bool
		want map[int16]protocol.ItemStack
		kept bool
	}{
		{"takes the hotbar from its end", 1, false, map[int16]protocol.ItemStack{
			1: empty, 0: empty, 44: servertest.ItemStack(t, "minecraft:oak_planks", 4),
		}, false},
		{"as many as the ingredients allow", 64, false, map[int16]protocol.ItemStack{
			1: empty, 0: empty, 44: servertest.ItemStack(t, "minecraft:oak_planks", 64),
		}, false},
		{"with no room spends nothing", 1, true, map[int16]protocol.ItemStack{}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

			logs := servertest.ItemStack(t, "minecraft:oak_log", tc.logs)
			w.SetCreativeSlot(36, logs)
			w.Click(36, 0, protocol.ClickModePickup)
			w.ExpectClickResult(map[int16]protocol.ItemStack{36: {}}, logs)
			w.Click(1, 0, protocol.ClickModePickup)
			w.ExpectClickResult(map[int16]protocol.ItemStack{
				1: servertest.ItemStack(t, "minecraft:oak_log", tc.logs),
				0: servertest.ItemStack(t, "minecraft:oak_planks", 4),
			}, protocol.ItemStack{})
			if tc.full {
				for slot := int16(9); slot <= 44; slot++ {
					w.SetCreativeSlot(slot, servertest.ItemStack(t, "minecraft:dirt", 64))
				}
			}

			w.Click(0, 0, protocol.ClickModeQuickMove)
			w.ExpectClickResult(tc.want, protocol.ItemStack{})
			if tc.kept {
				w.Click(1, 0, protocol.ClickModePickup)
				w.ExpectClickResult(map[int16]protocol.ItemStack{1: {}}, logs)
			}
		})
	}
}
