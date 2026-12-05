package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
)

const (
	stoneInputSlot  = int16(0)
	stoneResultSlot = int16(1)
	stoneHotbar0    = int16(2 + (player.HotbarSlot - player.MainSlot))
)

func openStonecutterCreative(t *testing.T, w *servertest.WindowedClient) []protocol.ItemStack {
	t.Helper()
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:stonecutter", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	w.UseBlock(4, 64, 0)
	return w.ExpectContainerOpen(protocol.MenuStonecutter, false, 4, 64, 0)
}

func openStonecutterSurvival(t *testing.T, srv *server.Server, w *servertest.WindowedClient) []protocol.ItemStack {
	t.Helper()
	srv.GiveSlot("Testificate", player.HotbarSlot, servertest.ItemStack(t, "minecraft:stonecutter", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.SettleAndCollect(func(int32, []byte) {})
	w.UseBlock(4, 64, 0)
	return w.ExpectContainerOpen(protocol.MenuStonecutter, false, 4, 64, 0)
}

func expectSelectedStonecutterProps(w *servertest.WindowedClient, selected int32) {
	w.T.Helper()
	props := servertest.CollectWindowProps(w)
	if got, ok := props[server.StonecutterSelectedProperty]; !ok || got != selected {
		w.T.Errorf("the selection property = %d (present %t), want %d", got, ok, selected)
	}
}

func expectNothingCutsStone(w *servertest.WindowedClient) {
	w.T.Helper()
	w.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlaySoundEffect:
			r := protocol.NewReader(data)
			sound := r.ReadVarInt()
			var name string
			if sound == 0 {
				name = r.ReadString(32767)
			} else {
				name, _ = servertest.SoundEventName(sound - 1)
			}
			if name == "minecraft:ui.stonecutter.take_result" {
				w.T.Error("a take the window had nothing for still played its sound")
			}
		case protocol.IDPlayContainerProperty, protocol.IDPlayContainerSlot:
			w.T.Errorf("a dead window exchange changed the window (packet 0x%02X)", id)
		}
	})
}

func TestTheStonecutterCutsWhatItsButtonsPick(t *testing.T) {
	t.Parallel()
	_, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	slots := openStonecutterCreative(t, w)
	if len(slots) != 2+36 {
		t.Fatalf("the stonecutter window has %d slots, want its 2 and the player's 36", len(slots))
	}
	expectSelectedStonecutterProps(w, 0)
	servertest.ForgetWindowProps(w)

	stone := servertest.ItemStack(t, "minecraft:stone", 3)
	w.SetCreativeSlot(36, stone)
	w.Click(stoneHotbar0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{stoneHotbar0: {}}, stone)
	w.Click(stoneInputSlot, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{stoneInputSlot: stone}, protocol.ItemStack{})
	expectSelectedStonecutterProps(w, -1)
	servertest.ForgetWindowProps(w)

	w.ClickButton(0)
	expectCorrectedSlots(w, map[int16]protocol.ItemStack{
		stoneResultSlot: servertest.ItemStack(t, "minecraft:chiseled_stone_bricks", 1),
	})
	expectSelectedStonecutterProps(w, 0)
	servertest.ForgetWindowProps(w)

	w.Click(stoneResultSlot, 0, protocol.ClickModePickup)
	expectStonecutterTake(w, map[int16]protocol.ItemStack{
		stoneInputSlot: servertest.ItemStack(t, "minecraft:stone", 2),
	}, servertest.ItemStack(t, "minecraft:chiseled_stone_bricks", 1))
	if _, moved := servertest.CollectWindowProps(w)[server.StonecutterSelectedProperty]; moved {
		t.Error("the take moved a selection that still has its input")
	}
	servertest.ForgetWindowProps(w)

	w.ClickButton(2)
	expectCorrectedSlots(w, map[int16]protocol.ItemStack{
		stoneResultSlot: servertest.ItemStack(t, "minecraft:cobblestone_slab", 2),
	})
	expectSelectedStonecutterProps(w, 2)
	servertest.ForgetWindowProps(w)
	w.Click(stoneResultSlot, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{}, servertest.ItemStack(t, "minecraft:chiseled_stone_bricks", 1))
	w.Click(stoneHotbar0+1, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		stoneHotbar0 + 1: servertest.ItemStack(t, "minecraft:chiseled_stone_bricks", 1),
	}, protocol.ItemStack{})

	w.Click(stoneResultSlot, 0, protocol.ClickModePickup)
	expectStonecutterTake(w, map[int16]protocol.ItemStack{
		stoneInputSlot: servertest.ItemStack(t, "minecraft:stone", 1),
	}, servertest.ItemStack(t, "minecraft:cobblestone_slab", 2))

	w.Click(stoneResultSlot, 0, protocol.ClickModePickup)
	expectStonecutterTake(w, map[int16]protocol.ItemStack{
		stoneInputSlot:  protocol.ItemStack{},
		stoneResultSlot: protocol.ItemStack{},
	}, servertest.ItemStack(t, "minecraft:cobblestone_slab", 4))
	expectSelectedStonecutterProps(w, -1)
	servertest.ForgetWindowProps(w)

	w.Click(stoneResultSlot, 0, protocol.ClickModePickup)
	expectNothingCutsStone(w)
	w.ClickButton(0)
	expectNothingCutsStone(w)
}

func TestARightClickOnTheStonecuttersResultCutsTheWholeOffer(t *testing.T) {
	t.Parallel()
	_, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	openStonecutterCreative(t, w)
	servertest.ForgetWindowProps(w)

	stone := servertest.ItemStack(t, "minecraft:stone", 2)
	w.SetCreativeSlot(36, stone)
	w.Click(stoneHotbar0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{stoneHotbar0: {}}, stone)
	w.Click(stoneInputSlot, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{stoneInputSlot: stone}, protocol.ItemStack{})
	servertest.ForgetWindowProps(w)

	w.ClickButton(2)
	expectCorrectedSlots(w, map[int16]protocol.ItemStack{
		stoneResultSlot: servertest.ItemStack(t, "minecraft:cobblestone_slab", 2),
	})
	servertest.ForgetWindowProps(w)

	w.Click(stoneResultSlot, 1, protocol.ClickModePickup)
	expectStonecutterTake(w, map[int16]protocol.ItemStack{
		stoneInputSlot: servertest.ItemStack(t, "minecraft:stone", 1),
	}, servertest.ItemStack(t, "minecraft:cobblestone_slab", 2))
	if _, moved := servertest.CollectWindowProps(w)[server.StonecutterSelectedProperty]; moved {
		t.Error("the take moved a selection that still has its input")
	}
}
