package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

func rawBundle(t *testing.T, entries ...protocol.ItemStack) protocol.ItemStack {
	t.Helper()
	stack := protocol.ItemStack{ItemID: servertest.ItemID(t, "minecraft:bundle"), Count: 1}
	if len(entries) == 0 {
		return stack
	}
	var value protocol.Buffer
	value.PutVarInt(int32(len(entries)))
	for _, entry := range entries {
		value.PutVarInt(entry.ItemID)
		value.PutVarInt(entry.Count)
		value.PutVarInt(0) // no components added
		value.PutVarInt(0) // none taken back to defaults
	}
	stack.Raw = []protocol.RawComponent{{
		Type: protocol.DataComponentBundleContents,
		Data: value.Bytes(),
	}}
	return stack
}

func TestABundleOnTheCursorFillsFromTheClickedStack(t *testing.T) {
	t.Parallel()
	_, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	empty := rawBundle(t)
	stones := servertest.ItemStack(t, "minecraft:stone", 64)
	w.SetCreativeSlot(36, empty)
	w.SetCreativeSlot(37, stones)

	w.Click(36, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{36: {}}, empty)

	w.Click(37, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{37: {}}, rawBundle(t, stones))
}

func TestAClickedBundleTakesTheCursorStack(t *testing.T) {
	t.Parallel()
	_, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	stones := servertest.ItemStack(t, "minecraft:stone", 64)
	w.SetCreativeSlot(36, stones)
	w.SetCreativeSlot(37, rawBundle(t))

	w.Click(36, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{36: {}}, stones)

	w.Click(37, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{37: rawBundle(t, stones)}, protocol.ItemStack{})
}

func TestARightClickOnABundleGivesItsStackToTheCursor(t *testing.T) {
	t.Parallel()
	_, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	stones := servertest.ItemStack(t, "minecraft:stone", 64)
	w.SetCreativeSlot(36, rawBundle(t, stones))

	w.Click(36, 1, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{36: rawBundle(t)}, stones)
}

func TestARightClickTakesTheSelectedBundleItem(t *testing.T) {
	t.Parallel()
	_, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	stones := servertest.ItemStack(t, "minecraft:stone", 64)
	dirt := servertest.ItemStack(t, "minecraft:dirt", 64)
	w.SetCreativeSlot(36, rawBundle(t, stones, dirt))

	w.SelectBundle(36, 1)
	w.Click(36, 1, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{36: rawBundle(t, stones)}, dirt)
}
