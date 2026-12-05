package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

func TestDragIntoASharedChestTellsTheOtherViewer(t *testing.T) {
	t.Parallel()
	_, connect := servertest.Start(t, servertest.BlockTestConfig())

	bob := servertest.WindowedOf(t, "Bob", connect())
	bob.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:chest", 1))
	bob.PlaceBlock(4, 63, 0, protocol.FaceTop)
	bob.ExpectBlockAck()

	alice := servertest.WindowedOf(t, "Alice", connect())
	aliceEntity := bob.ExpectPlayerAdded("Alice")
	bob.ExpectAnnouncement("multiplayer.player.joined", "Alice")

	alice.UseBlock(4, 64, 0)
	alice.ExpectContainerOpen(protocol.MenuGeneric9x3, true, 4, 64, 0)
	alice.ExpectLid(4, 64, 0, 1)
	bob.ExpectLid(4, 64, 0, 1)
	bob.UseBlock(4, 64, 0)
	bob.ExpectContainerOpen(protocol.MenuGeneric9x3, true, 4, 64, 0)
	alice.ExpectLid(4, 64, 0, 2)
	bob.ExpectLid(4, 64, 0, 2)
	bob.ExpectUseEchoes(4, 64, 0, protocol.FaceTop)

	sticks64 := servertest.ItemStack(t, "minecraft:stick", 64)
	sticks32 := servertest.ItemStack(t, "minecraft:stick", 32)
	alice.SetCreativeSlot(37, sticks64)
	alice.Click(55, 0, protocol.ClickModePickup)
	alice.ExpectClickResult(map[int16]protocol.ItemStack{55: {}}, sticks64)
	alice.Click(-999, 0, protocol.ClickModeDrag)
	alice.Drain()
	alice.Click(10, 1, protocol.ClickModeDrag)
	alice.Click(54, 1, protocol.ClickModeDrag)
	alice.Drain()
	alice.Click(-999, 2, protocol.ClickModeDrag)
	alice.ExpectClickResult(map[int16]protocol.ItemStack{
		10: sticks32,
		54: sticks32,
	}, protocol.ItemStack{})

	entries := bob.ExpectEquipment(aliceEntity)
	if got := servertest.EquipEntry(entries, 0); !got.Equal(sticks32) {
		bob.T.Errorf("Alice's held item = %+v, want the thirty-two sticks", got)
	}

	bob.AwaitWindowSlot(10, sticks32)
}
