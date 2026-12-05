package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
)

const (
	cartMapSlot    = int16(0)
	cartAddSlot    = int16(1)
	cartResultSlot = int16(2)
	cartHotbar0    = int16(3 + (player.HotbarSlot - player.MainSlot))
)

func openCartography(t *testing.T, w *servertest.WindowedClient) ([]protocol.ItemStack, protocol.Text) {
	t.Helper()
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:cartography_table", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	w.UseBlock(4, 64, 0)
	return w.ExpectOpenTitle(protocol.MenuCartography, -1, 4, 64, 0)
}

func openCartographySurvival(t *testing.T, srv *server.Server, w *servertest.WindowedClient) ([]protocol.ItemStack, protocol.Text) {
	t.Helper()
	srv.GiveSlot("Testificate", player.HotbarSlot, servertest.ItemStack(t, "minecraft:cartography_table", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.SettleAndCollect(func(int32, []byte) {})
	w.UseBlock(4, 64, 0)
	return w.ExpectOpenTitle(protocol.MenuCartography, -1, 4, 64, 0)
}

const cartMapID = 7

func withSavedMap(t *testing.T, cfg *config.Config, scale byte, locked bool, ids ...int32) *config.Config {
	t.Helper()
	cfg.LevelName = t.TempDir()
	for _, id := range ids {
		servertest.WriteMapSavedData(t, cfg.LevelName, id, scale, locked, make([]byte, servertest.MapSide*servertest.MapSide))
	}
	return cfg
}

func filledMap(t *testing.T, count int32) protocol.ItemStack {
	t.Helper()
	return mapOf(t, count, cartMapID)
}

func mapOf(t *testing.T, count, id int32) protocol.ItemStack {
	t.Helper()
	m := servertest.ItemStack(t, "minecraft:filled_map", count)
	m.SetMapID(id)
	return m
}

func expectMadeMap(t *testing.T, w *servertest.WindowedClient, hotbar int16, made protocol.ItemStack) servertest.MapDataUpdate {
	t.Helper()
	id, _ := made.MapIDOf()
	var update *servertest.MapDataUpdate
	w.Click(hotbar, 0, protocol.ClickModePickup)
	w.ExpectClickResultTap(map[int16]protocol.ItemStack{hotbar: made}, protocol.ItemStack{}, func(packetID int32, data []byte) {
		if packetID == protocol.IDPlayMapData {
			if u := servertest.ParseMapData(t, data); u.ID() == id {
				update = &u
			}
		}
	})
	if update != nil {
		return *update
	}
	return w.ExpectMapData(t, id)
}

func markedMap(t *testing.T, count int32, mark int32) protocol.ItemStack {
	t.Helper()
	m := filledMap(t, count)
	m.SetMapPostProcessing(mark)
	return m
}

func feedCartography(t *testing.T, w *servertest.WindowedClient, maps, addition, result protocol.ItemStack) {
	t.Helper()
	w.SetCreativeSlot(36, maps)
	w.SetCreativeSlot(37, addition)
	w.Click(cartHotbar0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{cartHotbar0: {}}, maps)
	w.Click(cartMapSlot, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{cartMapSlot: maps}, protocol.ItemStack{})
	w.Click(cartHotbar0+1, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{cartHotbar0 + 1: {}}, addition)
	w.Click(cartAddSlot, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		cartAddSlot:    addition,
		cartResultSlot: result,
	}, protocol.ItemStack{})
}

func expectNothingFromTheTable(w *servertest.WindowedClient) {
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
			if name == "minecraft:ui.cartography_table.take_result" {
				w.T.Error("a take the table had nothing for still played its sound")
			}
		case protocol.IDPlayContainerProperty, protocol.IDPlayContainerSlot:
			w.T.Errorf("a dead window exchange changed the window (packet 0x%02X)", id)
		}
	})
}

func TestPaperZoomsTheCartographyTableMap(t *testing.T) {
	t.Parallel()
	_, w := servertest.OpenWindowed(t, withSavedMap(t, servertest.BlockTestConfig(), 0, false, cartMapID))

	openCartography(t, w)

	maps := filledMap(t, 2)
	paper := servertest.ItemStack(t, "minecraft:paper", 2)
	zoomed := markedMap(t, 1, protocol.MapPostProcessingScale)
	feedCartography(t, w, maps, paper, zoomed)

	w.Click(cartResultSlot, 0, protocol.ClickModePickup)
	expectCartographyTake(w, map[int16]protocol.ItemStack{
		cartMapSlot: filledMap(t, 1),
		cartAddSlot: servertest.ItemStack(t, "minecraft:paper", 1),
	}, mapOf(t, 1, 0))

	if update := expectMadeMap(t, w, cartHotbar0+2, mapOf(t, 1, 0)); update.Scale != 1 || update.Locked {
		t.Errorf("the zoomed map's data has scale %d locked %v, want scale 1 unlocked", update.Scale, update.Locked)
	}

	w.Click(cartResultSlot, 0, protocol.ClickModePickup)
	expectCartographyTake(w, map[int16]protocol.ItemStack{
		cartMapSlot:    protocol.ItemStack{},
		cartAddSlot:    protocol.ItemStack{},
		cartResultSlot: protocol.ItemStack{},
	}, mapOf(t, 1, 1))

	w.Click(cartResultSlot, 0, protocol.ClickModePickup)
	expectNothingFromTheTable(w)
}

func TestAnEmptyMapClonesTheCartographyTableMap(t *testing.T) {
	t.Parallel()
	_, w := servertest.OpenWindowed(t, withSavedMap(t, servertest.BlockTestConfig(), 0, false, cartMapID))

	openCartography(t, w)

	maps := filledMap(t, 1)
	emptyMaps := servertest.ItemStack(t, "minecraft:map", 2)
	feedCartography(t, w, maps, emptyMaps, filledMap(t, 2))

	w.Click(cartResultSlot, 0, protocol.ClickModePickup)
	expectCartographyTake(w, map[int16]protocol.ItemStack{
		cartMapSlot:    protocol.ItemStack{},
		cartAddSlot:    servertest.ItemStack(t, "minecraft:map", 1),
		cartResultSlot: protocol.ItemStack{},
	}, filledMap(t, 2))
}

func TestAGlassPaneLocksTheCartographyTableMap(t *testing.T) {
	t.Parallel()
	_, w := servertest.OpenWindowed(t, withSavedMap(t, servertest.BlockTestConfig(), 2, false, cartMapID))

	openCartography(t, w)

	maps := filledMap(t, 1)
	panes := servertest.ItemStack(t, "minecraft:glass_pane", 2)
	locked := markedMap(t, 1, protocol.MapPostProcessingLock)
	feedCartography(t, w, maps, panes, locked)

	w.Click(cartResultSlot, 0, protocol.ClickModePickup)
	expectCartographyTake(w, map[int16]protocol.ItemStack{
		cartMapSlot:    protocol.ItemStack{},
		cartAddSlot:    servertest.ItemStack(t, "minecraft:glass_pane", 1),
		cartResultSlot: protocol.ItemStack{},
	}, mapOf(t, 1, 0))
	if update := expectMadeMap(t, w, cartHotbar0+2, mapOf(t, 1, 0)); update.Scale != 2 || !update.Locked {
		t.Errorf("the locked map's data has scale %d locked %v, want scale 2 locked", update.Scale, update.Locked)
	}
}

func swapCartographyInput(t *testing.T, w *servertest.WindowedClient, slot, hotbar int16, stack, was protocol.ItemStack) {
	t.Helper()
	w.SetCreativeSlot(36+hotbar, stack)
	w.Click(cartHotbar0+hotbar, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{cartHotbar0 + hotbar: {}}, stack)
	w.Click(slot, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{slot: stack}, was)
	if !was.Empty() {
		w.Click(cartHotbar0+hotbar, 0, protocol.ClickModePickup)
		w.ExpectClickResult(map[int16]protocol.ItemStack{cartHotbar0 + hotbar: was}, protocol.ItemStack{})
	}
	w.Click(cartResultSlot, 0, protocol.ClickModePickup)
	expectNothingFromTheTable(w)
}
