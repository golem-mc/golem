package datapack

import (
	"archive/zip"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestDecodeAdvancementMatchesTheGeneratedTree(t *testing.T) {
	jar := "../../../reference-server/versions/" + protocol.GameVersion + "/server-" + protocol.GameVersion + ".jar"
	zr, err := zip.OpenReader(jar)
	if err != nil {
		t.Skip("no reference server jar at " + jar)
	}
	defer zr.Close()
	checked := 0
	for _, want := range registry.Advancements {
		f, err := zr.Open("data/minecraft/advancement/" + strings.TrimPrefix(want.ID, "minecraft:") + ".json")
		if err != nil {
			continue
		}
		data, _ := io.ReadAll(f)
		f.Close()
		got, err := DecodeAdvancement(nil, want.ID, data)
		if err != nil {
			t.Errorf("%s: %v", want.ID, err)
			continue
		}
		if got.Display != nil {
			d := *got.Display
			d.IconStack = nil
			got.Display = &d
		}
		locations := func(a registry.Advancement) (out []string) {
			for _, c := range a.Criteria {
				out = append(out, canon(reflect.ValueOf(c.Location)))
			}
			return out
		}
		if !slices.Equal(locations(got), locations(want)) {
			t.Errorf("%s decoded locations %v, want %v", want.ID, locations(got), locations(want))
		}
		got.Criteria, want.Criteria = slices.Clone(got.Criteria), slices.Clone(want.Criteria)
		for i := range got.Criteria {
			got.Criteria[i].Location = nil
		}
		for i := range want.Criteria {
			want.Criteria[i].Location = nil
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s decoded as\n%+v\nwant\n%+v", want.ID, got, want)
		}
		checked++
	}
	if checked < len(registry.Advancements)/2 {
		t.Errorf("compared %d of %d advancements", checked, len(registry.Advancements))
	}
}

func TestDecodeAdvancementRefusesWhatVanillaRefuses(t *testing.T) {
	const crit = `"criteria":{"a":{"trigger":"minecraft:tick"}}`
	for name, body := range map[string]string{
		"no criteria":            `{"criteria":{}}`,
		"requirement unknown":    `{` + crit + `,"requirements":[["a","b"]]}`,
		"criterion unrequired":   `{"criteria":{"a":{"trigger":"minecraft:tick"},"b":{"trigger":"minecraft:tick"}},"requirements":[["a"]]}`,
		"unknown trigger":        `{"criteria":{"a":{"trigger":"mod:x"}}}`,
		"spear count zero":       `{"criteria":{"a":{"trigger":"minecraft:spear_mobs","conditions":{"count":0}}}}`,
		"invalid trigger id":     `{"criteria":{"a":{"trigger":"Not A Trigger"}}}`,
		"invalid parent id":      `{"parent":"Bad Id",` + crit + `}`,
		"unknown item":           `{` + crit + `,"display":{"icon":{"id":"minecraft:nope"},"title":"t","description":"d"}}`,
		"invalid title":          `{` + crit + `,"display":{"icon":{"id":"minecraft:stick"},"title":{},"description":"d"}}`,
		"invalid icon component": `{` + crit + `,"display":{"icon":{"id":"minecraft:stick","components":{"minecraft:enchantment_glint_override":"nope"}},"title":"t","description":"d"}}`,
	} {
		if _, err := DecodeAdvancement(nil, "pk:x", []byte(body)); err == nil {
			t.Errorf("%s: decoded, want an error", name)
		}
	}
}

func TestDecodeAdvancementReadsLootAndFunctionRewards(t *testing.T) {
	const crit = `"criteria":{"a":{"trigger":"minecraft:tick"}}`
	for body, want := range map[string][]string{
		`{` + crit + `,"rewards":{"loot":"l","function":"x:y"}}`:         {"minecraft:l"},
		`{` + crit + `,"rewards":{"loot":["x:l","m"],"function":"x:y"}}`: {"x:l", "minecraft:m"},
	} {
		adv, err := DecodeAdvancement(nil, "pk:x", []byte(body))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(adv.Loot, want) || adv.Function != "x:y" {
			t.Errorf("loot %v function %q, want %v and x:y", adv.Loot, adv.Function, want)
		}
	}
}

func TestDecodeAdvancementReadsLiteralTextAndUnqualifiedNames(t *testing.T) {
	adv, err := DecodeAdvancement(nil, "pk:x", []byte(`{"parent":"pk:root","display":{"icon":{"id":"stick","count":2},
		"title":"Plain","description":{"text":"Words"},"frame":"goal","hidden":true},"rewards":{"experience":7},
		"criteria":{"b":{"trigger":"minecraft:changed_dimension","conditions":{"to":"the_nether"}},
		"a":{"trigger":"minecraft:inventory_changed","conditions":{"items":[{"items":["stick","minecraft:dirt"]}]}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	d := adv.Display
	if adv.Parent != "pk:root" || adv.Experience != 7 || d == nil || d.Title != "Plain" || !d.TitleLiteral ||
		d.Description != "Words" || !d.DescriptionLiteral || d.Frame != 2 || !d.Hidden || d.IconCount != 2 || !d.ShowToast {
		t.Errorf("decoded %+v display %+v", adv, d)
	}
	stick, _ := registry.ItemID("minecraft:stick")
	dirt, _ := registry.ItemID("minecraft:dirt")
	want := []int32{min(stick, dirt), max(stick, dirt)}
	if len(adv.Criteria) != 2 || adv.Criteria[0].Name != "a" || !reflect.DeepEqual(adv.Criteria[0].Items, [][]int32{want}) ||
		adv.Criteria[1].To != "minecraft:the_nether" {
		t.Errorf("criteria %+v", adv.Criteria)
	}
	if !reflect.DeepEqual(adv.Requirements, [][]string{{"a"}, {"b"}}) {
		t.Errorf("requirements %v, want one group per criterion", adv.Requirements)
	}
}

func TestDecodeAdvancementIgnoresWhatVanillaIgnoresAndNeverFiresWhatItCannotTest(t *testing.T) {
	adv, err := DecodeAdvancement(nil, "pk:x", []byte(`{"extra":1,"display":{"icon":{"id":"minecraft:stick","extra":1},"title":"t","description":"d","extra":1},
		"criteria":{"a":{"trigger":"minecraft:inventory_changed","extra":1,"conditions":{"player":[],"slots":{},"items":[{"items":"minecraft:stick"}]}},
		"b":{"trigger":"minecraft:inventory_changed","conditions":{"items":[{"items":"minecraft:stick","count":2}]}},
		"c":{"trigger":"minecraft:consume_item","conditions":{"player":[]}},
		"d":{"trigger":"minecraft:consume_item","conditions":{"item":{"items":"minecraft:stick"}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	for i, wantUnmodelled := range []bool{false, false, false, false} {
		if got := adv.Criteria[i].Unmodelled; got != wantUnmodelled {
			t.Errorf("criterion %s unmodelled = %v, want %v", adv.Criteria[i].Name, got, wantUnmodelled)
		}
	}
}

func TestStructureLocationPredicatesDecode(t *testing.T) {
	for _, tc := range []struct {
		name, location string
		want           []string
		unmodelled     bool
	}{
		{"single", `"structures":"fortress"`, []string{"minecraft:fortress"}, false},
		{"list", `"structures":["fortress","bastion_remnant"]`, []string{"minecraft:fortress", "minecraft:bastion_remnant"}, false},
		{"empty", `"structures":[]`, []string{}, false},
		{"tag", `"structures":"#minecraft:eye_of_ender_located"`, []string{"minecraft:stronghold"}, false},
		{"combined", `"structures":"fortress","biomes":"plains"`, []string{"minecraft:fortress"}, false},
		{"light is modelled", `"structures":"fortress","light":{"light":7}`, []string{"minecraft:fortress"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"criteria":{"here":{"trigger":"minecraft:location","conditions":{"player":[{
				"type":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:location":{` + tc.location + `}}}]}}}}`
			adv, err := DecodeAdvancement(nil, "pk:here", []byte(body))
			if err != nil {
				t.Fatal(err)
			}
			got := adv.Criteria[0]
			var structures []string
			if len(got.Player) == 1 {
				structures = got.Player[0].(registry.LootEntityProperties).Predicate.Location.Structures
			}
			if !reflect.DeepEqual(structures, tc.want) || got.Unmodelled != tc.unmodelled {
				t.Errorf("decoded %+v, want structures %v, unmodelled %v", got, tc.want, tc.unmodelled)
			}
		})
	}
}

func TestDecodeAdvancementReads263Conditions(t *testing.T) {
	adv, err := DecodeAdvancement(nil, "pk:x", []byte(`{"criteria":{
		"a":{"trigger":"location","conditions":{"player":{"type":"entity_properties","entity":"this",
			"predicate":{"minecraft:location":{"structures":"minecraft:stronghold"}}}}},
		"b":{"trigger":"item_used_on_block","conditions":{"location":{"type":"minecraft:all_of","terms":[
			{"type":"minecraft:location_check","predicate":{"block":{"blocks":"#minecraft:beehives"},"smokey":true}},
			{"type":"minecraft:match_tool","predicate":{"items":"minecraft:glass_bottle"}}]}}},
		"c":{"trigger":"placed_block","conditions":{"location":{"type":"minecraft:match_block","blocks":"minecraft:creaking_heart",
			"state":{"creaking_heart_state":"awake"}}}},
		"d":{"trigger":"player_killed_entity","conditions":{"entity":{"type":"minecraft:entity_properties","entity":"this",
			"predicate":{"minecraft:distance":{"horizontal":{"min":50.0}},"minecraft:entity_type":"minecraft:skeleton"}},
			"killing_blow":{"tags":[{"expected":true,"id":"#minecraft:is_projectile"}]}}},
		"e":{"trigger":"recipe_crafted","conditions":{"recipes":"minecraft:crafter","ingredients":[{"items":"minecraft:stick"}]}},
		"f":{"trigger":"player_generates_container_loot","conditions":{"loot_tables":"minecraft:archaeology/desert_well"}},
		"g":{"trigger":"using_item","conditions":{"item":{"items":"minecraft:spyglass"},"player":{"type":"minecraft:entity_properties",
			"entity":"this","predicate":{"minecraft:type_specific/player":{"looking_at":{"minecraft:entity_type":"minecraft:ghast"}}}}}},
		"h":{"trigger":"bee_nest_destroyed","conditions":{"blocks":"minecraft:bee_nest","num_bees_inside":3,
			"item":{"predicates":{"minecraft:enchantments":[{"enchantments":"minecraft:silk_touch","levels":{"min":1}}]}}}},
		"i":{"trigger":"enter_block","conditions":{"blocks":"minecraft:end_gateway"}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range adv.Criteria {
		if c.Unmodelled {
			t.Errorf("criterion %s is unmodelled: %+v", c.Name, c)
		}
	}
	c := adv.Criteria
	if want := []registry.LootCondition{registry.LootEntityProperties{Entity: "this", Predicate: registry.LootEntityPredicate{
		Location: &registry.LootLocationCheck{Structures: []string{"minecraft:stronghold"}}}}}; !reflect.DeepEqual(c[0].Player, want) {
		t.Errorf("a's player = %+v, want the stronghold", c[0].Player)
	}
	if want := []registry.LootCondition{registry.LootLocationCheck{Block: "#minecraft:beehives", Properties: []registry.LootStateProperty{}, Smokey: new(true)}}; !reflect.DeepEqual(c[1].Location, want) || len(c[1].Items) != 1 {
		t.Errorf("b = %+v, want a smoked beehive and a glass bottle", c[1])
	}
	if want := []registry.LootCondition{registry.LootMatchBlock{Blocks: []string{"minecraft:creaking_heart"}, Properties: []registry.LootStateProperty{{Key: "creaking_heart_state", Value: "awake"}}}}; !reflect.DeepEqual(c[2].Location, want) {
		t.Errorf("c's location = %+v, want an awake creaking heart", c[2].Location)
	}
	if d := c[3]; len(d.Contexts["entity"]) != 1 || d.Damage == nil || len(d.Damage.Conds) != 1 {
		t.Errorf("d = %+v, want a skeleton shot from 50 blocks", d)
	}
	if c[4].RecipeID != "minecraft:crafter" || len(c[4].Items) != 1 || c[5].LootTable != "minecraft:archaeology/desert_well" {
		t.Errorf("e, f = %+v, %+v, want the crafter recipe and the desert well loot", c[4], c[5])
	}
	if len(c[6].Player) != 1 || len(c[6].Items) != 1 {
		t.Errorf("g = %+v, want a spyglass at a ghast", c[6])
	}
	if want := []registry.LootCondition{registry.LootMatchBlock{Blocks: []string{"minecraft:bee_nest"}, Properties: []registry.LootStateProperty{}}}; !reflect.DeepEqual(c[7].Location, want) ||
		!c[7].Bees.Matches(3) || c[7].Bees.Matches(2) || c[7].Enchantment != "minecraft:silk_touch" {
		t.Errorf("h = %+v, want a silk-touched bee nest with 3 bees", c[7])
	}
	if want := []registry.LootCondition{registry.LootBlockState{Block: "minecraft:end_gateway", Properties: []registry.LootStateProperty{}}}; !reflect.DeepEqual(c[8].Location, want) {
		t.Errorf("i's location = %+v, want the end gateway", c[8].Location)
	}
}

func TestDecodeAdvancementKeepsEntityConditionsAsLootConditions(t *testing.T) {
	adv, err := DecodeAdvancement(nil, "pk:x", []byte(`{"criteria":{
		"tame":{"trigger":"minecraft:tame_animal","conditions":{"entity":[{"condition":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:nbt":"{Tags:[\"a\"]}"}}]}},
		"bred":{"trigger":"minecraft:bred_animals","conditions":{"child":[{"condition":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:flags":{"is_baby":true}}}]}},
		"cure":{"trigger":"minecraft:cured_zombie_villager","conditions":{"villager":[{"condition":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:entity_type":"minecraft:villager"}}]}},
		"fx":{"trigger":"minecraft:effects_changed","conditions":{"effects":{"minecraft:speed":{"amplifier":{"min":1}}}}},
		"arrow":{"trigger":"minecraft:killed_by_arrow","conditions":{"victims":[[{"condition":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:nbt":"{Tags:[\"a\"]}"}}]]}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]registry.AdvancementCriterion{}
	for _, c := range adv.Criteria {
		if c.Unmodelled {
			t.Errorf("criterion %s is unmodelled", c.Name)
		}
		by[c.Name] = c
	}
	if len(by["tame"].Contexts["entity"]) != 1 || len(by["bred"].Contexts["child"]) != 1 || len(by["cure"].Contexts["villager"]) != 1 {
		t.Errorf("entity conditions not kept: %+v %+v %+v", by["tame"].Contexts, by["bred"].Contexts, by["cure"].Contexts)
	}
	if by["fx"].EffectStates["minecraft:speed"].AmplifierMin == nil || len(by["arrow"].VictimConds) != 1 {
		t.Errorf("effect or victims conditions not kept: %+v %+v", by["fx"].EffectStates, by["arrow"].VictimConds)
	}
}

func TestDecodeAdvancementReadsStyledTextAndIconComponents(t *testing.T) {
	adv, err := DecodeAdvancement(nil, "pk:styled", []byte(`{
		"display": {
			"icon": {
				"id": "minecraft:stone",
				"components": {
					"minecraft:enchantment_glint_override": true,
					"minecraft:item_model": "minecraft:diamond"
				}
			},
			"title": {"text": "Gold", "color": "gold", "bold": true},
			"description": {"translate": "pk.desc", "with": ["stone"], "fallback": "Find stone"}
		},
		"criteria": {"a": {"trigger": "minecraft:tick"}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	d := adv.Display
	if d == nil || d.TitleText == nil || d.DescriptionText == nil || d.IconStack == nil {
		t.Fatalf("display = %+v, want TitleText, DescriptionText and IconStack", d)
	}
	titleFields, ok := nbt.CompoundView(protocol.TextTag(*d.TitleText))
	if !ok || titleFields["text"] != nbt.String("Gold") || titleFields["color"] != nbt.String("gold") || !protocol.FlagOn(titleFields["bold"]) {
		t.Errorf("title tag = %v, want Gold in gold bold", titleFields)
	}
	descFields, ok := nbt.CompoundView(protocol.TextTag(*d.DescriptionText))
	if !ok || descFields["translate"] != nbt.String("pk.desc") || descFields["fallback"] != nbt.String("Find stone") {
		t.Errorf("description tag = %v, want translate pk.desc with fallback", descFields)
	}
	if d.IconStack.GlintOverride != protocol.GlintShown {
		t.Errorf("icon glint = %v, want GlintShown", d.IconStack.GlintOverride)
	}
	if model, ok := d.IconStack.ItemModelOf(); !ok || model != "minecraft:diamond" {
		t.Errorf("icon item_model = %q (%v), want minecraft:diamond", model, ok)
	}

	adv2, err := DecodeAdvancement(nil, "pk:list", []byte(`{
		"display": {
			"icon": "minecraft:player_head",
			"title": [{"text": "A", "color": "red"}, {"text": "B"}],
			"description": {"text": "Desc", "italic": true}
		},
		"criteria": {"a": {"trigger": "minecraft:tick"}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if adv2.Display == nil || adv2.Display.TitleText == nil || adv2.Display.DescriptionText == nil || adv2.Display.IconStack != nil {
		t.Errorf("list display = %+v, want TitleText, DescriptionText and nil IconStack", adv2.Display)
	}
}

func TestDecodeAdvancementReadsItemPredicatesLevelsDurabilityAndPotions(t *testing.T) {
	adv, err := DecodeAdvancement(nil, "pk:x", []byte(`{"criteria":{
		"a":{"trigger":"minecraft:inventory_changed","conditions":{"items":[{"items":"minecraft:stick","count":2}]}},
		"b":{"trigger":"minecraft:item_durability_changed","conditions":{"durability":{"max":1},"delta":-1}},
		"c":{"trigger":"minecraft:enchanted_item","conditions":{"levels":{"min":30}}},
		"d":{"trigger":"minecraft:brewed_potion","conditions":{"potion":{"potions":"minecraft:swiftness"}}},
		"e":{"trigger":"minecraft:brewed_potion","conditions":{"potion":{"effects":{}}}},
		"g":{"trigger":"minecraft:brewed_potion","conditions":{"potion":{"potions":"#minecraft:tradeable"}}},
		"f":{"trigger":"minecraft:killed_by_arrow","conditions":{"fired_from_weapon":{"items":"minecraft:bow","count":2}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := adv.Criteria
	if c[0].Unmodelled || len(c[0].ItemTests) != 1 || c[0].ItemTests[0] == nil {
		t.Errorf("count predicate: %+v", c[0])
	}
	if c[1].Unmodelled || !c[1].Durability.Matches(1) || c[1].Durability.Matches(2) || !c[1].Delta.Matches(-1) || c[1].Delta.Matches(0) {
		t.Errorf("durability criterion: %+v", c[1])
	}
	if c[2].Unmodelled || !c[2].Levels.Matches(30) || c[2].Levels.Matches(29) {
		t.Errorf("levels criterion: %+v", c[2])
	}
	if want := registry.MustPotion("minecraft:swiftness"); c[3].Unmodelled || !reflect.DeepEqual(c[3].Potions, []int32{want}) {
		t.Errorf("potion criterion: %+v", c[3])
	}
	if !c[4].Unmodelled {
		t.Error("an effects predicate stays unmodelled")
	}
	if c[6].Unmodelled || len(c[6].Potions) == 0 {
		t.Errorf("potion tag criterion: %+v", c[6])
	}
	if c[5].Unmodelled || len(c[5].ItemTests) != 1 || c[5].ItemTests[0] == nil {
		t.Errorf("a counted weapon predicate is kept whole: %+v", c[5])
	}
}

func TestDecodeAdvancementRefusesMalformedVictims(t *testing.T) {
	_, err := DecodeAdvancement(nil, "pk:x", []byte(`{"criteria":{
		"arrow":{"trigger":"minecraft:killed_by_arrow","conditions":{"victims":{}}}}}`))
	if err == nil {
		t.Error("a victims object decoded without an error")
	}
}

func TestDecodeAdvancementBeeNestAndDistanceStartPosition(t *testing.T) {
	adv, err := DecodeAdvancement(nil, "pk:x", []byte(`{"criteria":{
		"bee_tag":{"trigger":"minecraft:bee_nest_destroyed","conditions":{
			"blocks":"#minecraft:beehives",
			"state":{"honey_level":"5"},
			"num_bees_inside":{"min":1,"max":3},
			"item":{"items":"minecraft:diamond_axe","predicates":{"minecraft:enchantments":[{"enchantments":"minecraft:silk_touch","levels":{"min":1}}]}}}},
		"bee_list":{"trigger":"minecraft:bee_nest_destroyed","conditions":{
			"blocks":["minecraft:bee_nest","minecraft:beehive"],
			"num_bees_inside":0}},
		"bee_legacy":{"trigger":"minecraft:bee_nest_destroyed","conditions":{
			"block":"minecraft:bee_nest"}},
		"nether":{"trigger":"minecraft:nether_travel","conditions":{
			"distance":{"horizontal":{"min":10}},
			"start_position":{"biomes":"minecraft:plains","position":{"x":{"min":0,"max":100},"z":{"min":-50}}}}},
		"fall":{"trigger":"minecraft:fall_from_height","conditions":{
			"distance":{"y":{"min":379.0}},
			"start_position":{"position":{"y":{"min":319.0}}}}},
		"lava":{"trigger":"minecraft:ride_entity_in_lava","conditions":{
			"distance":{"horizontal":{"min":5}},
			"start_position":{"dimension":"minecraft:overworld","light":{"light":{"min":7}}}}},
		"boom":{"trigger":"minecraft:fall_after_explosion","conditions":{
			"distance":{"y":{"min":7.0}},
			"start_position":{"block":{"blocks":["minecraft:stone","minecraft:dirt"]}}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]registry.AdvancementCriterion{}
	for _, c := range adv.Criteria {
		if c.Unmodelled {
			t.Errorf("criterion %s is unmodelled: %+v", c.Name, c)
		}
		by[c.Name] = c
	}
	if got := by["bee_tag"]; len(got.Location) != 1 || !got.Bees.Matches(1) || !got.Bees.Matches(3) || got.Bees.Matches(0) || got.Bees.Matches(4) || len(got.ItemTests) != 1 || got.ItemTests[0] == nil {
		t.Errorf("bee_tag = %+v", got)
	} else if mb, ok := got.Location[0].(registry.LootMatchBlock); !ok || len(mb.Blocks) < 2 || !reflect.DeepEqual(mb.Properties, []registry.LootStateProperty{{Key: "honey_level", Value: "5"}}) {
		t.Errorf("bee_tag location = %+v", got.Location)
	}
	if got := by["bee_list"]; !got.Bees.Matches(0) || got.Bees.Matches(1) {
		t.Errorf("bee_list bees = %+v, want exact 0", got.Bees)
	} else if want := []registry.LootCondition{registry.LootMatchBlock{Blocks: []string{"minecraft:bee_nest", "minecraft:beehive"}, Properties: []registry.LootStateProperty{}}}; !reflect.DeepEqual(got.Location, want) {
		t.Errorf("bee_list location = %+v, want %+v", got.Location, want)
	}
	if want := []registry.LootCondition{registry.LootMatchBlock{Blocks: []string{"minecraft:bee_nest"}, Properties: []registry.LootStateProperty{}}}; !reflect.DeepEqual(by["bee_legacy"].Location, want) {
		t.Errorf("bee_legacy location = %+v, want %+v", by["bee_legacy"].Location, want)
	}
	if want := []registry.LootCondition{registry.LootLocationCheck{
		Biomes: []string{"minecraft:plains"},
		Position: &[3]registry.AdvancementRange{
			{Min: 0, Max: 100, HasMin: true, HasMax: true},
			{},
			{Min: -50, HasMin: true},
		},
	}}; !reflect.DeepEqual(by["nether"].Location, want) {
		t.Errorf("nether location = %+v, want %+v", by["nether"].Location, want)
	}
	if want := []registry.LootCondition{registry.LootLocationCheck{
		Position: &[3]registry.AdvancementRange{{}, {Min: 319, HasMin: true}, {}},
	}}; !reflect.DeepEqual(by["fall"].Location, want) {
		t.Errorf("fall location = %+v, want %+v", by["fall"].Location, want)
	}
	if want := []registry.LootCondition{registry.LootLocationCheck{
		Dimension: "minecraft:overworld",
		Light:     &registry.AdvancementRange{Min: 7, HasMin: true},
	}}; !reflect.DeepEqual(by["lava"].Location, want) {
		t.Errorf("lava location = %+v, want %+v", by["lava"].Location, want)
	}
	if want := []registry.LootCondition{registry.LootLocationCheck{
		Blocks:     []string{"minecraft:stone", "minecraft:dirt"},
		Properties: []registry.LootStateProperty{},
	}}; !reflect.DeepEqual(by["boom"].Location, want) {
		t.Errorf("boom location = %+v, want %+v", by["boom"].Location, want)
	}

	_, err = DecodeAdvancement(nil, "pk:bad", []byte(`{"criteria":{
		"bad":{"trigger":"minecraft:bee_nest_destroyed","conditions":{"num_bees_inside":{"bad":1}}}}}`))
	if err == nil || !strings.Contains(err.Error(), "bee_nest_destroyed") || !strings.Contains(err.Error(), "num_bees_inside") {
		t.Errorf("bad num_bees_inside err = %v, want error naming bee_nest_destroyed and num_bees_inside", err)
	}
}
