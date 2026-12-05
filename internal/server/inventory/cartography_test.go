package inventory

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
)

func cartographyView(mapStack, additional, result protocol.ItemStack) View {
	return View{Kind: KindCartography, Menu: []protocol.ItemStack{mapStack, additional, result}}
}

const cartographyHotbarSlot = CartographyResultSlot + 1 + (player.HotbarSlot - player.MainSlot)

func cartographyMap(t *testing.T, count int32) protocol.ItemStack {
	t.Helper()
	s := protocol.ItemStack{ItemID: itemID(t, "minecraft:filled_map"), Count: count}
	s.SetMapID(0)
	return s
}

func cartographyMarkedMap(t *testing.T, count int32, mark int32) protocol.ItemStack {
	t.Helper()
	s := cartographyMap(t, count)
	s.SetMapPostProcessing(mark)
	return s
}

func dirt(t *testing.T) protocol.ItemStack {
	t.Helper()
	return protocol.ItemStack{ItemID: itemID(t, "minecraft:dirt"), Count: 1}
}

func TestTheCartographyTakeSpendsOneOfEachInput(t *testing.T) {
	maps := cartographyMap(t, 2)
	paper := protocol.ItemStack{ItemID: itemID(t, "minecraft:paper"), Count: 2}
	paperOne := paper
	paperOne.Count = 1
	mapOne := maps
	mapOne.Count = 1
	zoomed := cartographyMarkedMap(t, 1, protocol.MapPostProcessingScale)

	inv := &player.Inventory{}
	view := cartographyView(maps, paper, zoomed)
	session := &Session{}
	var outcome Outcome
	session.Click(view, inv, protocol.ClickModePickup, 0, CartographyResultSlot, false, 0, &outcome)
	if got := session.Carried; !got.Equal(mapOne) {
		t.Errorf("carried = %+v, want the take's plain map", got)
	}
	if got := view.Menu[0]; !got.Equal(mapOne) {
		t.Errorf("the map = %+v, want one map of two", got)
	}
	if got := view.Menu[1]; !got.Equal(paperOne) {
		t.Errorf("the addition = %+v, want one paper of two", got)
	}
	if got := view.Menu[CartographyResultSlot]; !got.Equal(zoomed) {
		t.Errorf("the result = %+v, want the answer still on offer", got)
	}
	if !outcome.CartographyTaken {
		t.Error("the take was not marked, want its sound paid for")
	}

	outcome = Outcome{}
	session.Click(view, inv, protocol.ClickModePickup, 0, cartographyHotbarSlot, false, 0, &outcome)
	if got := inv.Slots[player.HotbarSlot]; !got.Equal(mapOne) {
		t.Errorf("the hotbar = %+v, want the taken map put away", got)
	}
	if !session.Carried.Empty() {
		t.Errorf("the cursor = %+v, want it emptied by the put-away", session.Carried)
	}

	outcome = Outcome{}
	session.Click(view, inv, protocol.ClickModePickup, 0, CartographyResultSlot, false, 0, &outcome)
	if got := session.Carried; !got.Equal(mapOne) {
		t.Errorf("carried = %+v, want the second take's map", got)
	}
	if !view.Menu[0].Empty() || !view.Menu[1].Empty() {
		t.Errorf("the inputs = %+v, want both spent", view.Menu[:CartographyResultSlot])
	}
	if !view.Menu[CartographyResultSlot].Empty() {
		t.Errorf("the result = %+v, want nothing left to make", view.Menu[CartographyResultSlot])
	}
	if !slices.Contains(outcome.Announce, 0) || !slices.Contains(outcome.Announce, 1) ||
		!slices.Contains(outcome.Announce, CartographyResultSlot) {
		t.Errorf("announced %v, want both inputs and the emptied result", outcome.Announce)
	}

	outcome = Outcome{}
	session.Click(view, inv, protocol.ClickModePickup, 0, CartographyResultSlot, false, 0, &outcome)
	if got := session.Carried; !got.Equal(mapOne) {
		t.Errorf("carried = %+v, want the take to have given nothing", got)
	}
	if len(outcome.Announce) != 0 || outcome.CartographyTaken {
		t.Errorf("announced %v (taken %t), want a dead window", outcome.Announce, outcome.CartographyTaken)
	}
}

func TestTheCartographyTakeStripsTheMark(t *testing.T) {
	maps := cartographyMap(t, 2)
	paper := protocol.ItemStack{ItemID: itemID(t, "minecraft:paper"), Count: 2}
	mapOne := maps
	mapOne.Count = 1
	zoomed := cartographyMarkedMap(t, 1, protocol.MapPostProcessingScale)

	view := cartographyView(maps, paper, zoomed)
	session := &Session{}
	var outcome Outcome
	session.Click(view, &player.Inventory{}, protocol.ClickModePickup, 0, CartographyResultSlot, false, 0, &outcome)
	if got := session.Carried; !got.Equal(mapOne) {
		t.Errorf("the taken map = %+v, want the mark stripped", got)
	}
	if got := view.Menu[CartographyResultSlot]; !got.Equal(zoomed) {
		t.Errorf("the offer = %+v, want it still marked after the take", got)
	}

	inv := &player.Inventory{}
	view = cartographyView(maps, paper, zoomed)
	session = &Session{}
	outcome = Outcome{}
	session.Click(view, inv, protocol.ClickModeQuickMove, 0, CartographyResultSlot, false, 0, &outcome)
	if got := inv.Slots[player.HotbarSlot+8]; !got.Equal(maps) {
		t.Errorf("the shifted maps = %+v, want the mark stripped", got)
	}

	inv = &player.Inventory{}
	view = cartographyView(maps, paper, zoomed)
	session = &Session{}
	outcome = Outcome{}
	session.Click(view, inv, protocol.ClickModeSwap, 0, CartographyResultSlot, false, 0, &outcome)
	if got := inv.Slots[player.HotbarSlot]; !got.Equal(mapOne) {
		t.Errorf("the swapped map = %+v, want the mark stripped", got)
	}

	view = cartographyView(maps, paper, zoomed)
	session = &Session{}
	outcome = Outcome{}
	session.Click(view, &player.Inventory{}, protocol.ClickModeThrow, 0, CartographyResultSlot, false, 0, &outcome)
	if len(outcome.Dropped) != 1 || !outcome.Dropped[0].Equal(mapOne) {
		t.Errorf("the dropped map = %v, want the mark stripped", outcome.Dropped)
	}

	full := maps
	full.Count = stackMax(maps)
	view = cartographyView(maps, paper, zoomed)
	session = &Session{}
	outcome = Outcome{}
	session.Click(view, &player.Inventory{}, protocol.ClickModeClone, 0, CartographyResultSlot, true, 0, &outcome)
	if got := session.Carried; !got.Equal(full) {
		t.Errorf("the cloned map = %+v, want the mark stripped", got)
	}
}

func TestAShiftClickRoutesTheCartographyTable(t *testing.T) {
	maps := cartographyMap(t, 2)
	paper := protocol.ItemStack{ItemID: itemID(t, "minecraft:paper"), Count: 3}
	dirt := protocol.ItemStack{ItemID: itemID(t, "minecraft:dirt"), Count: 3}

	inv := &player.Inventory{}
	inv.Set(player.HotbarSlot, maps)
	view := cartographyView(protocol.ItemStack{}, protocol.ItemStack{}, protocol.ItemStack{})
	var outcome Outcome
	session := &Session{}
	session.Click(view, inv, protocol.ClickModeQuickMove, 0, cartographyHotbarSlot, false, 0, &outcome)
	if got := view.Menu[0]; !got.Equal(maps) {
		t.Errorf("the map slot = %+v, want the whole stack of maps", got)
	}
	if got := inv.Slots[player.HotbarSlot]; !got.Empty() {
		t.Errorf("the hotbar = %+v, want it emptied by the move", got)
	}

	for _, addition := range []protocol.ItemStack{paper,
		{ItemID: itemID(t, "minecraft:map"), Count: 3},
		{ItemID: itemID(t, "minecraft:glass_pane"), Count: 3}} {
		inv = &player.Inventory{}
		inv.Set(player.HotbarSlot, addition)
		view = cartographyView(protocol.ItemStack{}, protocol.ItemStack{}, protocol.ItemStack{})
		outcome = Outcome{}
		session.Click(view, inv, protocol.ClickModeQuickMove, 0, cartographyHotbarSlot, false, 0, &outcome)
		if got := view.Menu[1]; !got.Equal(addition) {
			t.Errorf("an item of ID %d moved to %+v, want the addition taking them whole",
				addition.ItemID, view.Menu[1])
		}
		if got := inv.Slots[player.HotbarSlot]; !got.Empty() {
			t.Errorf("an item of ID %d stayed in the hotbar, want the move to have taken it",
				addition.ItemID)
		}
	}

	inv = &player.Inventory{}
	inv.Set(player.HotbarSlot, maps)
	view = cartographyView(maps, protocol.ItemStack{}, protocol.ItemStack{})
	outcome = Outcome{}
	session.Click(view, inv, protocol.ClickModeQuickMove, 0, cartographyHotbarSlot, false, 0, &outcome)
	if got := inv.Slots[player.MainSlot]; !got.Empty() {
		t.Errorf("the main rows took %+v, want the map left in the hotbar", got)
	}

	inv = &player.Inventory{}
	inv.Set(player.HotbarSlot, dirt)
	view = cartographyView(protocol.ItemStack{}, protocol.ItemStack{}, protocol.ItemStack{})
	outcome = Outcome{}
	session.Click(view, inv, protocol.ClickModeQuickMove, 0, cartographyHotbarSlot, false, 0, &outcome)
	if got := inv.Slots[player.MainSlot]; !got.Equal(dirt) {
		t.Errorf("the main rows = %+v, want the dirt among them", got)
	}
	if got := view.Menu[0]; !got.Empty() {
		t.Errorf("the map slot did take %+v, want the dirt never laid", got)
	}

	inv = &player.Inventory{}
	view = cartographyView(maps, paper, protocol.ItemStack{})
	outcome = Outcome{}
	session.Click(view, inv, protocol.ClickModeQuickMove, 0, 1, false, 0, &outcome)
	if got := inv.Slots[player.MainSlot]; !got.Equal(paper) {
		t.Errorf("the main rows = %+v, want the addition's paper", got)
	}
	if !view.Menu[1].Empty() {
		t.Errorf("the addition = %+v, want it shifted home", view.Menu[1])
	}
}
