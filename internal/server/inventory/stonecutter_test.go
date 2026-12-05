package inventory

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
)

func stonecutterView(input, result protocol.ItemStack) View {
	return View{Kind: KindStonecutter, Menu: []protocol.ItemStack{input, result}}
}

const stonecutterHotbarSlot = StonecutterResultSlot + 1 + (player.HotbarSlot - player.MainSlot)

func TestTheStonecuttersRecipesNumberInTheOrderSent(t *testing.T) {
	stone := itemID(t, "minecraft:stone")

	if got, ok := StonecutterResult(stone, 0); !got.Equal(protocol.ItemStack{
		ItemID: itemID(t, "minecraft:chiseled_stone_bricks"), Count: 1,
	}) || !ok {
		t.Errorf("stone's recipe 0 = %+v, %t, want its chiseled bricks", got, ok)
	}
	if got, ok := StonecutterResult(stone, 2); !got.Equal(protocol.ItemStack{
		ItemID: itemID(t, "minecraft:cobblestone_slab"), Count: 2,
	}) || !ok {
		t.Errorf("stone's recipe 2 = %+v, %t, want the two slabs", got, ok)
	}

	for _, miss := range []int32{11, -1} {
		if got, ok := StonecutterResult(stone, miss); ok || !got.Empty() {
			t.Errorf("stone's recipe %d = %+v, %t, want nothing", miss, got, ok)
		}
	}
	if got, ok := StonecutterResult(0, 0); ok || !got.Empty() {
		t.Errorf("an empty cut = %+v, %t, want nothing", got, ok)
	}
}

func TestTheStonecutterSpendsOneInputPerTake(t *testing.T) {
	stone := protocol.ItemStack{ItemID: itemID(t, "minecraft:stone"), Count: 2}
	bricks := protocol.ItemStack{ItemID: itemID(t, "minecraft:stone_bricks"), Count: 1}
	stoneTwo := stone
	stoneTwo.Count = 1

	view := stonecutterView(stone, bricks)
	session := &Session{}
	var outcome Outcome
	session.Click(view, &player.Inventory{}, protocol.ClickModePickup, 0, StonecutterResultSlot, false, 0, &outcome)
	if got := session.Carried; !got.Equal(bricks) {
		t.Errorf("carried = %+v, want the result's stack", got)
	}
	if got := view.Menu[0]; !got.Equal(stoneTwo) {
		t.Errorf("the input = %+v, want one stone of two", got)
	}
	if got := view.Menu[StonecutterResultSlot]; !got.Equal(bricks) {
		t.Errorf("the result = %+v, want the cut still on offer", got)
	}
	if !outcome.StonecutterTaken {
		t.Error("the take was not marked, want its sound paid for")
	}

	outcome = Outcome{}
	session.Click(view, &player.Inventory{}, protocol.ClickModePickup, 0, StonecutterResultSlot, false, 0, &outcome)
	if got := session.Carried; got.Count != 2 {
		t.Errorf("carried = %+v, want both cuts' worth", got)
	}
	if !view.Menu[0].Empty() {
		t.Errorf("the input = %+v, want it spent", view.Menu[0])
	}
	if !view.Menu[StonecutterResultSlot].Empty() {
		t.Errorf("the result = %+v, want nothing left to cut", view.Menu[StonecutterResultSlot])
	}
	if !slices.Contains(outcome.Announce, 0) || !slices.Contains(outcome.Announce, 1) {
		t.Errorf("announced %v, want the input and the emptied result", outcome.Announce)
	}

	outcome = Outcome{}
	session.Click(view, &player.Inventory{}, protocol.ClickModePickup, 0, StonecutterResultSlot, false, 0, &outcome)
	if got := session.Carried; got.Count != 2 {
		t.Errorf("carried = %+v, want the take to have given nothing", got)
	}
	if len(outcome.Announce) != 0 || outcome.StonecutterTaken {
		t.Errorf("announced %v (taken %t), want a dead window", outcome.Announce, outcome.StonecutterTaken)
	}
}

func TestAShiftClickFeedsTheStonecuttersInput(t *testing.T) {
	stone := protocol.ItemStack{ItemID: itemID(t, "minecraft:stone"), Count: 5}
	dirt := protocol.ItemStack{ItemID: itemID(t, "minecraft:dirt"), Count: 5}

	inv := &player.Inventory{}
	inv.Set(player.HotbarSlot, stone)
	view := stonecutterView(protocol.ItemStack{}, protocol.ItemStack{})
	var outcome Outcome
	session := &Session{}
	session.Click(view, inv, protocol.ClickModeQuickMove, 0, stonecutterHotbarSlot, false, 0, &outcome)
	if got := view.Menu[0]; !got.Equal(stone) {
		t.Errorf("the input = %+v, want the whole stack of stone", got)
	}
	if got := inv.Slots[player.HotbarSlot]; !got.Empty() {
		t.Errorf("the hotbar = %+v, want it emptied by the move", got)
	}

	inv = &player.Inventory{}
	inv.Set(player.HotbarSlot, dirt)
	view = stonecutterView(protocol.ItemStack{}, protocol.ItemStack{})
	outcome = Outcome{}
	session.Click(view, inv, protocol.ClickModeQuickMove, 0, stonecutterHotbarSlot, false, 0, &outcome)
	if got := view.Menu[0]; !got.Empty() {
		t.Errorf("the input = %+v, want the dirt left out of it", got)
	}
	if got := inv.Slots[player.MainSlot]; !got.Equal(dirt) {
		t.Errorf("the main rows = %+v, want the dirt among them", got)
	}

	inv = &player.Inventory{}
	view = stonecutterView(stone, protocol.ItemStack{})
	outcome = Outcome{}
	session.Click(view, inv, protocol.ClickModeQuickMove, 0, 0, false, 0, &outcome)
	if got := inv.Slots[player.MainSlot]; !got.Equal(stone) {
		t.Errorf("the main rows = %+v, want the input's stone", got)
	}
	if !view.Menu[0].Empty() {
		t.Errorf("the input = %+v, want it shifted home", view.Menu[0])
	}
}
