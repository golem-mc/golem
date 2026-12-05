package inventory

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func brewedBottle(t *testing.T, item, potion string) protocol.ItemStack {
	t.Helper()
	var contents protocol.Buffer
	contents.PutBool(true)
	contents.PutVarInt(registry.MustPotion(potion))
	contents.PutBool(false)
	contents.PutVarInt(0)
	contents.PutBool(false)
	return protocol.ItemStack{
		ItemID: itemID(t, item),
		Count:  1,
		Raw:    []protocol.RawComponent{{Type: protocol.DataComponentPotionContents, Data: contents.Bytes()}},
	}
}

func TestBrewingFuelFallsThroughToTheIngredientSlot(t *testing.T) {
	blaze := protocol.ItemStack{ItemID: itemID(t, "minecraft:blaze_powder"), Count: 1}
	container := slots{
		{}, {}, {},
		{},
		{ItemID: blaze.ItemID, Count: 64},
	}
	inv := &player.Inventory{}
	inv.Set(player.MainSlot, blaze)
	var outcome Outcome
	session := &Session{}
	session.Click(View{Kind: KindBrewingStand, ID: 1, Entity: container}, inv,
		protocol.ClickModeQuickMove, 0, 5, false, 0, &outcome)
	if !container[3].Equal(blaze) {
		t.Errorf("ingredient slot = %+v, want the blaze powder from the full fuel slot", container[3])
	}
	if !inv.Slots[player.MainSlot].Empty() {
		t.Errorf("the player's slot = %+v, want it emptied by the move", inv.Slots[player.MainSlot])
	}
}

func TestBrewingMixRunsVanillasMixes(t *testing.T) {
	for _, brew := range []struct{ item, potion, ingredient, to string }{
		{"minecraft:potion", "minecraft:water", "minecraft:nether_wart", "minecraft:awkward"},
		{"minecraft:potion", "minecraft:water", "minecraft:sugar", "minecraft:mundane"},
		{"minecraft:potion", "minecraft:water", "minecraft:glowstone_dust", "minecraft:thick"},
		{"minecraft:potion", "minecraft:awkward", "minecraft:sugar", "minecraft:swiftness"},
		{"minecraft:potion", "minecraft:awkward", "minecraft:breeze_rod", "minecraft:wind_charged"},
		{"minecraft:potion", "minecraft:night_vision", "minecraft:redstone", "minecraft:long_night_vision"},
		{"minecraft:potion", "minecraft:healing", "minecraft:fermented_spider_eye", "minecraft:harming"},
		{"minecraft:potion", "minecraft:awkward", "minecraft:phantom_membrane", "minecraft:slow_falling"},
		{"minecraft:potion", "minecraft:water", "minecraft:fermented_spider_eye", "minecraft:weakness"},
		{"minecraft:splash_potion", "minecraft:leaping", "minecraft:fermented_spider_eye", "minecraft:slowness"},
	} {
		bottle := brewedBottle(t, brew.item, brew.potion)
		ingredient := protocol.ItemStack{ItemID: itemID(t, brew.ingredient), Count: 1}
		want := brewedBottle(t, brew.item, brew.to)
		if got := BrewingMix(ingredient, bottle); !got.Equal(want) {
			t.Errorf("mixing %s into a %s of %s gave %+v, want the %s potion",
				brew.ingredient, brew.item, brew.potion, got, brew.to)
		}
		if !Brewable([]protocol.ItemStack{bottle, {}, {}, ingredient}) {
			t.Errorf("a %s bottle and %s are not brewable", brew.potion, brew.ingredient)
		}
	}

	for _, brew := range []struct{ item, ingredient, to, potion string }{
		{"minecraft:potion", "minecraft:gunpowder", "minecraft:splash_potion", "minecraft:water"},
		{"minecraft:splash_potion", "minecraft:dragon_breath", "minecraft:lingering_potion", "minecraft:healing"},
		{"minecraft:potion", "minecraft:gunpowder", "minecraft:splash_potion", "minecraft:strong_healing"},
	} {
		ingredient := protocol.ItemStack{ItemID: itemID(t, brew.ingredient), Count: 1}
		got := BrewingMix(ingredient, brewedBottle(t, brew.item, brew.potion))
		if want := brewedBottle(t, brew.to, brew.potion); !got.Equal(want) {
			t.Errorf("mixing %s into a %s of %s gave %+v, want the %s of %s",
				brew.ingredient, brew.item, brew.potion, got, brew.to, brew.potion)
		}
	}
}

func TestBrewingMixLeavesWhatNoMixFits(t *testing.T) {
	waterBottle := brewedBottle(t, "minecraft:potion", "minecraft:water")
	turtle := protocol.ItemStack{ItemID: itemID(t, "minecraft:turtle_helmet"), Count: 1}
	if got := BrewingMix(turtle, waterBottle); !got.Equal(waterBottle) {
		t.Errorf("mixing a turtle helmet into water gave %+v, want the bottle untouched", got)
	}
	if Brewable([]protocol.ItemStack{waterBottle, {}, {}, turtle}) {
		t.Error("a water bottle and a turtle helmet claim a brew")
	}

	glass := protocol.ItemStack{ItemID: itemID(t, "minecraft:glass_bottle"), Count: 1}
	wart := protocol.ItemStack{ItemID: itemID(t, "minecraft:nether_wart"), Count: 1}
	if got := BrewingMix(wart, glass); !got.Equal(glass) {
		t.Errorf("mixing a nether wart into a glass bottle gave %+v, want the bottle untouched", got)
	}
	if Brewable([]protocol.ItemStack{glass, {}, {}, wart}) {
		t.Error("a glass bottle and a nether wart claim a brew")
	}

	gunpowder := protocol.ItemStack{ItemID: itemID(t, "minecraft:gunpowder"), Count: 1}
	for _, bottle := range []protocol.ItemStack{
		{ItemID: itemID(t, "minecraft:potion"), Count: 1},
		brewedBottle(t, "minecraft:potion", "minecraft:luck"),
	} {
		if Brewable([]protocol.ItemStack{bottle, {}, {}, gunpowder}) {
			t.Errorf("%+v and gunpowder claim a brew", bottle)
		}
		if got := BrewingMix(gunpowder, bottle); !got.Equal(bottle) {
			t.Errorf("mixing gunpowder into %+v gave %+v, want the potion untouched", bottle, got)
		}
	}

	if got := BrewingMix(wart, protocol.ItemStack{}); !got.Empty() {
		t.Errorf("mixing into an empty slot gave %+v, want it empty", got)
	}
	if Brewable([]protocol.ItemStack{waterBottle, {}, {}}) {
		t.Error("a stand with no ingredient claims a brew")
	}
}
