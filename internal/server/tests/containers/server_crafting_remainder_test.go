package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

func TestCraftingACakeLeavesAnEmptyBucketPerMilkBucket(t *testing.T) {
	t.Parallel()
	_, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:crafting_table", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpen(protocol.MenuCrafting, false, 0, 0, 0)

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:milk_bucket", 1))
	w.SetCreativeSlot(37, servertest.ItemStack(t, "minecraft:milk_bucket", 1))
	w.SetCreativeSlot(38, servertest.ItemStack(t, "minecraft:milk_bucket", 1))
	w.SetCreativeSlot(39, servertest.ItemStack(t, "minecraft:sugar", 2))
	w.SetCreativeSlot(40, servertest.ItemStack(t, "minecraft:egg", 1))
	w.SetCreativeSlot(41, servertest.ItemStack(t, "minecraft:wheat", 3))
	w.PutInGrid(37, 1)
	w.PutInGrid(38, 2)
	w.PutInGrid(39, 3)
	w.PutInGrid(40, 4, 6)
	w.PutInGrid(41, 5)
	w.PutInGrid(42, 7, 8, 9)

	w.Click(0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		0: {},
		1: servertest.ItemStack(t, "minecraft:bucket", 1),
		2: servertest.ItemStack(t, "minecraft:bucket", 1),
		3: servertest.ItemStack(t, "minecraft:bucket", 1),
		4: {}, 5: {}, 6: {}, 7: {}, 8: {}, 9: {},
	}, servertest.ItemStack(t, "minecraft:cake", 1))
}
