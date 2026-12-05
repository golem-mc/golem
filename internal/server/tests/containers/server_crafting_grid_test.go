package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

func TestClosingTheInventoryPutsTheGridAndCursorBack(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	srv.GiveSlot("Testificate", 36, servertest.ItemStack(t, "minecraft:oak_log", 60))
	srv.GiveSlot("Testificate", 37, servertest.ItemStack(t, "minecraft:oak_log", 10))
	srv.GiveSlot("Testificate", 45, servertest.ItemStack(t, "minecraft:oak_log", 10))
	srv.GiveSlot("Testificate", 38, servertest.ItemStack(t, "minecraft:oak_log", 64))

	w.PutInGrid(38, 1, 2)

	w.CloseWindow()
	slots, carried := w.AwaitWindowZero()
	want := map[int]protocol.ItemStack{
		0:  {},
		1:  {},
		2:  {},
		36: servertest.ItemStack(t, "minecraft:oak_log", 64),
		45: servertest.ItemStack(t, "minecraft:oak_log", 64),
		37: servertest.ItemStack(t, "minecraft:oak_log", 16),
		38: {},
	}
	for slot, stack := range want {
		if got := slots[slot]; !got.Equal(stack) {
			t.Errorf("after close, slot %d = %+v, want %+v", slot, got, stack)
		}
		if got := srv.InventorySlot("Testificate", slot); slot != 0 && !got.Equal(stack) {
			t.Errorf("server's slot %d = %+v, want %+v", slot, got, stack)
		}
	}
	if !carried.Empty() {
		t.Errorf("cursor after close = %+v, want nothing", carried)
	}
}
