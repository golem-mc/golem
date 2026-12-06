package combat

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
)

func TestAnArmourSlotTakesOneOfAStack(t *testing.T) {
	t.Parallel()
	pumpkin := func(n int32) protocol.ItemStack { return servertest.ItemStack(t, "minecraft:carved_pumpkin", n) }
	type click struct {
		slot       int16
		mode       int32
		wantSlots  map[int16]protocol.ItemStack
		wantCursor protocol.ItemStack
	}
	tests := []struct {
		name   string
		from   int16
		extra  map[int16]protocol.ItemStack
		clicks []click
		want   map[int16]protocol.ItemStack
	}{
		{"pickup click on the head slot", player.MainSlot, nil, []click{
			{player.MainSlot, protocol.ClickModePickup, map[int16]protocol.ItemStack{player.MainSlot: {}}, pumpkin(64)},
			{player.ArmorSlot, protocol.ClickModePickup, map[int16]protocol.ItemStack{player.ArmorSlot: pumpkin(1)}, pumpkin(63)},
		}, map[int16]protocol.ItemStack{player.ArmorSlot: pumpkin(1)}},
		{"number key swap on the head slot", player.HotbarSlot, nil, []click{
			{player.ArmorSlot, protocol.ClickModeSwap, map[int16]protocol.ItemStack{player.ArmorSlot: pumpkin(1), player.HotbarSlot: pumpkin(63)}, protocol.ItemStack{}},
		}, map[int16]protocol.ItemStack{player.ArmorSlot: pumpkin(1), player.HotbarSlot: pumpkin(63)}},
		{"shift-click out of the player's things", player.MainSlot, nil, []click{
			{player.MainSlot, protocol.ClickModeQuickMove, map[int16]protocol.ItemStack{player.ArmorSlot: pumpkin(1), player.HotbarSlot: pumpkin(63), player.MainSlot: {}}, protocol.ItemStack{}},
		}, map[int16]protocol.ItemStack{player.ArmorSlot: pumpkin(1), player.HotbarSlot: pumpkin(63)}},
		{"shift-click onto a hotbar stack of the same item", player.MainSlot, map[int16]protocol.ItemStack{player.HotbarSlot: pumpkin(10), player.MainSlot: pumpkin(5)}, []click{
			{player.MainSlot, protocol.ClickModeQuickMove, map[int16]protocol.ItemStack{player.ArmorSlot: pumpkin(1), player.HotbarSlot: pumpkin(14), player.MainSlot: {}}, protocol.ItemStack{}},
		}, map[int16]protocol.ItemStack{player.ArmorSlot: pumpkin(1), player.HotbarSlot: pumpkin(14)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())
			w.SetCreativeSlot(tt.from, pumpkin(64))
			for slot, stack := range tt.extra {
				w.SetCreativeSlot(slot, stack)
			}
			for _, c := range tt.clicks {
				w.Click(c.slot, 0, c.mode)
				w.ExpectClickResult(c.wantSlots, c.wantCursor)
			}
			for slot, want := range tt.want {
				if got := srv.InventorySlot("Testificate", int(slot)); !got.Equal(want) {
					t.Errorf("slot %d = %+v, want %+v", slot, got, want)
				}
			}
		})
	}
}
