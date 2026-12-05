package inventory

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func grindstoneView(input0, input1, result protocol.ItemStack) View {
	return View{Kind: KindGrindstone, Menu: []protocol.ItemStack{input0, input1, result}}
}

const grindstoneHotbarSlot = GrindstoneResultSlot + 1 + (player.HotbarSlot - player.MainSlot)

func grindstoneEnchantedStack(t *testing.T, item, enchantment string, level int32) protocol.ItemStack {
	t.Helper()
	enchantID, ok := registry.EnchantmentID(enchantment)
	if !ok {
		t.Fatalf("the enchantment registry has no %s", enchantment)
	}
	s := protocol.ItemStack{ItemID: itemID(t, item), Count: 1}
	if s.ItemID == itemID(t, "minecraft:enchanted_book") {
		s.StoredEnchantments = map[int32]int32{enchantID: level}
		return s
	}
	s.Enchantments = map[int32]int32{enchantID: level}
	return s
}

func TestTheGrindstonesTakeEmptiesBothInputsAndCarriesTheWorth(t *testing.T) {
	sword := grindstoneEnchantedStack(t, "minecraft:diamond_sword", "minecraft:sharpness", 1)
	pick := grindstoneEnchantedStack(t, "minecraft:diamond_pickaxe", "minecraft:efficiency", 1)
	stripped := protocol.ItemStack{ItemID: itemID(t, "minecraft:diamond_sword"), Count: 1}

	view := grindstoneView(sword, pick, stripped)
	session := &Session{}
	var outcome Outcome
	session.Click(view, &player.Inventory{}, protocol.ClickModePickup, 0, GrindstoneResultSlot, false, 0, &outcome)
	if got := session.Carried; !got.Equal(stripped) {
		t.Errorf("carried = %+v, want the result's whole stack", got)
	}
	if got := view.Menu[0]; !got.Empty() {
		t.Errorf("the first input = %+v, want it emptied by the take", got)
	}
	if got := view.Menu[1]; !got.Empty() {
		t.Errorf("the second input = %+v, want it emptied by the take", got)
	}
	if !outcome.GrindstoneTaken {
		t.Error("the take was not marked, want its worth paid for")
	}
	if outcome.GrindstoneWorth != 2 {
		t.Errorf("the take's worth = %d, want one a magic each", outcome.GrindstoneWorth)
	}

	outcome = Outcome{}
	session.Click(view, &player.Inventory{}, protocol.ClickModePickup, 0, GrindstoneResultSlot, false, 0, &outcome)
	if got := session.Carried; !got.Equal(stripped) {
		t.Errorf("carried = %+v, want the emptied result to have given nothing", got)
	}
	if outcome.GrindstoneTaken || outcome.GrindstoneWorth != 0 {
		t.Errorf("taken %t worth %d, want a dead window", outcome.GrindstoneTaken, outcome.GrindstoneWorth)
	}
}

func TestAShiftClickFeedsTheGrindstonesInputs(t *testing.T) {
	sword := protocol.ItemStack{ItemID: itemID(t, "minecraft:diamond_sword"), Count: 1}
	stone := protocol.ItemStack{ItemID: itemID(t, "minecraft:stone"), Count: 3}

	inv := &player.Inventory{}
	inv.Set(player.HotbarSlot, sword)
	view := grindstoneView(protocol.ItemStack{}, protocol.ItemStack{}, protocol.ItemStack{})
	var outcome Outcome
	session := &Session{}
	session.Click(view, inv, protocol.ClickModeQuickMove, 0, grindstoneHotbarSlot, false, 0, &outcome)
	if got := view.Menu[0]; !got.Equal(sword) {
		t.Errorf("the first input = %+v, want the whole stack of the sword", got)
	}
	if got := inv.Slots[player.HotbarSlot]; !got.Empty() {
		t.Errorf("the hotbar = %+v, want it emptied by the move", got)
	}

	inv = &player.Inventory{}
	inv.Set(player.HotbarSlot, sword)
	view = grindstoneView(sword, protocol.ItemStack{}, protocol.ItemStack{})
	outcome = Outcome{}
	session = &Session{}
	session.Click(view, inv, protocol.ClickModeQuickMove, 0, grindstoneHotbarSlot, false, 0, &outcome)
	if got := view.Menu[1]; !got.Equal(sword) {
		t.Errorf("the second input = %+v, want the sword", got)
	}
	if !view.Menu[0].Equal(sword) {
		t.Errorf("the first input = %+v, want it left alone", view.Menu[0])
	}

	inv = &player.Inventory{}
	inv.Set(player.HotbarSlot, sword)
	view = grindstoneView(sword, sword, protocol.ItemStack{})
	outcome = Outcome{}
	session = &Session{}
	session.Click(view, inv, protocol.ClickModeQuickMove, 0, grindstoneHotbarSlot, false, 0, &outcome)
	if got := inv.Slots[player.MainSlot]; !got.Equal(sword) {
		t.Errorf("the main rows = %+v, want the sword moved into them", got)
	}
	if got := view.Menu[0]; !got.Equal(sword) {
		t.Errorf("the first input = %+v, want nothing laid without a free slot", got)
	}

	inv = &player.Inventory{}
	inv.Set(player.HotbarSlot, stone)
	view = grindstoneView(protocol.ItemStack{}, protocol.ItemStack{}, protocol.ItemStack{})
	outcome = Outcome{}
	session = &Session{}
	session.Click(view, inv, protocol.ClickModeQuickMove, 0, grindstoneHotbarSlot, false, 0, &outcome)
	if got := view.Menu[0]; !got.Empty() {
		t.Errorf("the first input = %+v, want the stone never laid", got)
	}
	if got := inv.Slots[player.HotbarSlot]; !got.Equal(stone) {
		t.Errorf("the hotbar = %+v, want the stone to have stayed", got)
	}

	inv = &player.Inventory{}
	view = grindstoneView(sword, protocol.ItemStack{}, protocol.ItemStack{})
	outcome = Outcome{}
	session = &Session{}
	session.Click(view, inv, protocol.ClickModeQuickMove, 0, 0, false, 0, &outcome)
	if got := inv.Slots[player.MainSlot]; !got.Equal(sword) {
		t.Errorf("the main rows = %+v, want the input's sword", got)
	}
	if !view.Menu[0].Empty() {
		t.Errorf("the first input = %+v, want it shifted home", view.Menu[0])
	}
}
