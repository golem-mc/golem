package items

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

func TestDoubleClickGatherFillsFromAPartialStackFirst(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:chest", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpen(protocol.MenuGeneric9x3, true, 4, 64, 0)

	stone := "minecraft:stone"
	w.SetCreativeSlot(36, servertest.ItemStack(t, stone, 64))
	w.Click(54, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{54: {}}, servertest.ItemStack(t, stone, 64))
	w.Click(0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{0: servertest.ItemStack(t, stone, 64)}, protocol.ItemStack{})

	w.SetCreativeSlot(36, servertest.ItemStack(t, stone, 30))
	w.Click(54, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{54: {}}, servertest.ItemStack(t, stone, 30))
	w.Click(1, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{1: servertest.ItemStack(t, stone, 30)}, protocol.ItemStack{})

	w.SetCreativeSlot(36, servertest.ItemStack(t, stone, 10))
	w.Click(54, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{54: {}}, servertest.ItemStack(t, stone, 10))

	w.Click(5, 0, protocol.ClickModeCollect)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		1: protocol.ItemStack{},
		0: servertest.ItemStack(t, stone, 40),
	}, servertest.ItemStack(t, stone, 64))

	contents := srv.InventoryAt(4, 64, 0)
	if got := contents[0]; !got.Equal(servertest.ItemStack(t, stone, 40)) {
		t.Errorf("chest slot 0 = %+v, want the forty the full stack was left with", got)
	}
	if got := contents[1]; !got.Empty() {
		t.Errorf("chest slot 1 = %+v, want it drained into the cursor", got)
	}
}
