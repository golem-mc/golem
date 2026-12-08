package datapack

import (
	"fmt"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func TestDecodeBrewingPotionSets(t *testing.T) {
	tag, ok := registry.PotionTagMembers("minecraft:tradeable")
	if !ok || len(tag) == 0 {
		t.Fatal("missing tradeable potion tag")
	}
	bottle := func(potion string) protocol.ItemStack {
		s := protocol.ItemStack{ItemID: item(t, "minecraft:potion"), Count: 1}
		s.SetPotion(registry.MustPotion(potion))
		return s
	}
	for _, tc := range []struct {
		predicate string
		match     []string
		noMatch   []string
	}{
		{`"water"`, []string{"minecraft:water"}, []string{"minecraft:awkward"}},
		{`["minecraft:water","minecraft:awkward"]`, []string{"minecraft:water", "minecraft:awkward"}, []string{"minecraft:thick"}},
		{`"#minecraft:tradeable"`, []string{tag[0]}, []string{"minecraft:water"}},
		{`[]`, nil, []string{"minecraft:water", "minecraft:awkward"}},
	} {
		t.Run(tc.predicate, func(t *testing.T) {
			set := decodeRecipe(t, fmt.Sprintf(`{"type":"brewing",
				"input":{"item":["minecraft:potion","minecraft:splash_potion"],"potion_contents":{"potions":%s}},
				"reagent":{"item":"#minecraft:planks"},
				"output":{"id":"minecraft:potion","components":{"minecraft:potion_contents":{"potion":"swiftness"}}}}`, tc.predicate))
			if len(set.Brewing) != 1 {
				t.Fatalf("got %d brewing rows, want 1", len(set.Brewing))
			}
			r := set.Brewing[0]
			if r.ID != "pk:r" || len(r.Input) != 2 || !slices.Contains(r.Input, item(t, "minecraft:splash_potion")) ||
				!slices.Contains(r.Reagent, item(t, "minecraft:oak_planks")) || r.ResultID != item(t, "minecraft:potion") ||
				r.ResultCount != 1 || r.InputPotion == nil {
				t.Fatalf("unexpected brewing row %+v", r)
			}
			for _, name := range tc.match {
				if !r.InputPotion(bottle(name)) {
					t.Errorf("input predicate rejected %s", name)
				}
			}
			for _, name := range tc.noMatch {
				if r.InputPotion(bottle(name)) {
					t.Errorf("input predicate matched %s", name)
				}
			}
		})
	}

	set := decodeRecipe(t, `{"type":"brewing",
		"input":{"item":"minecraft:potion","potion_contents":{"potions":"minecraft:water"}},
		"reagent":{"item":"minecraft:potion","potion_contents":{"effects":{"contains":[{"minecraft:speed":{"amplifier":0}}]}}},
		"output":{"id":"minecraft:potion","count":2,"components":{
			"minecraft:custom_name":"Elixir",
			"minecraft:potion_contents":{"custom_effects":[{"id":"minecraft:regeneration","amplifier":1,"duration":200}]}
		}}}`)
	if len(set.Brewing) != 1 {
		t.Fatalf("got %d brewing rows, want 1", len(set.Brewing))
	}
	r := set.Brewing[0]
	if r.ResultCount != 2 || r.ReagentPotion == nil {
		t.Fatalf("unexpected reagent/output recipe %+v", r)
	}
	if !r.ReagentPotion(bottle("minecraft:swiftness")) || r.ReagentPotion(bottle("minecraft:water")) {
		t.Error("reagent effects predicate did not match swiftness and reject water")
	}
	if len(set.Results["pk:r"]) != 2 {
		t.Errorf("result patch = %+v, want 2 components", set.Results["pk:r"])
	}

	set = decodeRecipe(t, `{"type":"brewing","input":{"item":"minecraft:brick"},
		"reagent":{"item":"minecraft:stick"},"output":{"id":"minecraft:glass_bottle"}}`)
	if set.Empty() || len(set.Brewing) != 1 || set.Brewing[0].Potion != -1 || set.Brewing[0].ResultPotion != -1 ||
		set.Brewing[0].InputPotion != nil || set.Brewing[0].ReagentPotion != nil {
		t.Fatalf("unconstrained recipe = %+v, want any input potion and no output potion", set)
	}
}
