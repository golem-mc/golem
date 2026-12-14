package datapack

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func TestDecodeEnchantmentSoundHolders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		raw  string
		want []protocol.SoundHolder
	}{
		{`"minecraft:item.trident.thunder"`, []protocol.SoundHolder{registry.SoundItemTridentThunder.Holder()}},
		{`["minecraft:entity.allay.ambient_with_item","example:custom","unqualified"]`, []protocol.SoundHolder{
			{ID: 0}, {ID: -1, Name: "example:custom"}, {ID: -1, Name: "unqualified"},
		}},
		{`[]`, nil},
	} {
		raw := fmt.Sprintf(`{"supported_items":"minecraft:trident","max_level":3,"effects":{"minecraft:post_piercing_attack":[{"effect":{"type":"minecraft:play_sound","sound":%s,"volume":1,"pitch":1}}]}}`, tc.raw)
		def, dropped, err := DecodeEnchantmentWith("example:sound", []byte(raw), nil)
		if err != nil || len(dropped) != 0 {
			t.Fatalf("decode: %v, dropped %v", err, dropped)
		}
		sound := def.Effects.PostPiercingAttack[0].Effect.PlaySound
		got := sound.Sounds
		if tc.raw[0] == '"' {
			got = []protocol.SoundHolder{sound.Sound}
		} else if sound.Sound != (protocol.SoundHolder{ID: -1}) {
			t.Errorf("list fallback = %+v, want empty inline", sound.Sound)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: holders = %+v, want %+v", tc.raw, got, tc.want)
		}
	}
}

func sameDef(t *testing.T, got, want registry.EnchantmentDef) bool {
	t.Helper()
	enc := func(d registry.EnchantmentDef) string {
		b, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(b), "[]", "null")
	}
	return enc(got) == enc(want)
}

func TestDecodeEnchantmentMatchesGeneratedTable(t *testing.T) {
	for _, name := range []string{"sharpness", "fire_aspect", "binding_curse", "soul_speed", "frost_walker"} {
		data, err := os.ReadFile("testdata/enchantment/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		got, dropped, err := DecodeEnchantmentWith("minecraft:"+name, data, nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		def, ok := registry.EnchantmentEffectsByID(registry.MustID("minecraft:enchantment", "minecraft:"+name))
		if !ok {
			t.Fatalf("no table entry for %s", name)
		}
		if !sameDef(t, got, *def) {
			t.Errorf("%s decoded to %+v, want %+v", name, got, *def)
		}
		if len(dropped) != 0 {
			t.Errorf("%s dropped %v", name, dropped)
		}
	}
	_, dropped, err := DecodeEnchantmentWith("pk:unknown", []byte(`{"supported_items":"minecraft:bow","max_level":1,"effects":{"pk:no_such_component":{}}}`), nil)
	if err != nil || len(dropped) != 1 {
		t.Errorf("unknown component: dropped %v, error %v", dropped, err)
	}
}

func TestDecodeEnchantmentUnknownEffectTypeFails(t *testing.T) {
	_, _, err := DecodeEnchantmentWith("pk:x", []byte(`{"supported_items":"minecraft:bow","max_level":1,
		"effects":{"minecraft:post_attack":[{"enchanted":"attacker","affected":"victim","effect":{"type":"minecraft:no_such_effect"}}]}}`), nil)
	if err == nil || errors.Is(err, ErrUnsupported) {
		t.Errorf("error %v: want a rejection, not an unsupported entry", err)
	}
}

func TestDecodeEnchantmentItemSets(t *testing.T) {
	def, dropped, err := DecodeEnchantmentWith("pk:x", []byte(`{
		"supported_items":["minecraft:diamond_sword","iron_sword"],
		"primary_items":"minecraft:bow",
		"exclusive_set":["minecraft:sharpness","pk:other"],
		"max_level":2,
		"effects":{"minecraft:damage":[{"effect":{"type":"minecraft:add","value":{"type":"minecraft:linear","base":5,"per_level_above_first":5}}}],
			"minecraft:tick":[],
			"minecraft:post_attack":[{"enchanted":"attacker","affected":"victim","effect":{"type":"minecraft:play_sound","sound":"minecraft:block.note_block.pling","volume":1,"pitch":{"type":"minecraft:clamped_normal"}}}]}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	sword, bow := registry.ItemDiamondSword, registry.ItemBow
	if !def.Supports(sword) || def.Supports(bow) || !def.PrimaryFor(bow) || def.PrimaryFor(sword) {
		t.Errorf("Supports/PrimaryFor wrong for %+v", def)
	}
	if !slices.Equal(def.ExclusiveList, []string{"minecraft:sharpness", "pk:other"}) {
		t.Errorf("ExclusiveList = %v", def.ExclusiveList)
	}
	if len(def.Effects.Damage) != 1 || def.Effects.PostAttack != nil {
		t.Errorf("effects = %+v", def.Effects)
	}
	if len(dropped) != 1 {
		t.Errorf("dropped = %v, want only the unsupported post_attack effect", dropped)
	}
}

func TestDecodeEnchantmentDamageHolderSets(t *testing.T) {
	for _, tc := range []struct {
		id   string
		want registry.DamageTypeSet
	}{
		{`"minecraft:lava"`, registry.DamageTypeSet{Types: []registry.DamageType{registry.DamageTypeLava}}},
		{`"lava"`, registry.DamageTypeSet{Types: []registry.DamageType{registry.DamageTypeLava}}},
		{`["minecraft:lava","fall"]`, registry.DamageTypeSet{Types: []registry.DamageType{registry.DamageTypeLava, registry.DamageTypeFall}}},
		{`[]`, registry.DamageTypeSet{Types: []registry.DamageType{}}},
		{`"#minecraft:is_fire"`, registry.DamageTypeSet{Tag: registry.DamageTypeTagIDIsFire, IsTag: true}},
		{`"minecraft:is_fire"`, registry.DamageTypeSet{Tag: registry.DamageTypeTagIDIsFire, IsTag: true}},
	} {
		for _, expected := range []bool{true, false} {
			raw := fmt.Sprintf(`{"supported_items":"minecraft:elytra","max_level":1,
    "effects":{"minecraft:damage_protection":[{"effect":{"type":"minecraft:add","value":10},
    "requirements":{"type":"minecraft:damage_source_properties","predicate":{"is_direct":false,
    "tags":[{"id":%s,"expected":%t},{"id":"#minecraft:bypasses_invulnerability","expected":false}]}}}]}}`, tc.id, expected)
			def, dropped, err := DecodeEnchantmentWith("pk:holders", []byte(raw), nil)
			if err != nil || len(dropped) != 0 {
				t.Fatalf("%s/%t: dropped %v, error %v", tc.id, expected, dropped, err)
			}
			c := def.Effects.DamageProtection[0].Requires
			if c.Direct != 0 || len(c.DamageTags) != 2 || !reflect.DeepEqual(c.DamageTags[0].Types, &tc.want) || c.DamageTags[0].Expected != expected {
				t.Errorf("%s/%t: condition %+v", tc.id, expected, c)
			}
		}
	}
}

func TestDecodeEnchantmentExponentialAndPredicateReference(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/enchantment/exponential.json")
	if err != nil {
		t.Fatal(err)
	}
	def, dropped, err := DecodeEnchantmentWith("pk:exp", data, nil)
	if err != nil || len(dropped) != 0 {
		t.Fatalf("exponential: %v, dropped %v", err, dropped)
	}
	all := def.Effects.FishingLuckBonus[0].Effect
	if len(all.Effects) != 2 || all.Effects[1].Kind != registry.EnchExponential || all.Effects[1].Exponent == nil {
		t.Errorf("exponential effect = %+v", all)
	}

	data, err = os.ReadFile("testdata/enchantment/predicate_ref.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, dropped, err = DecodeEnchantmentWith("pk:ref", data, nil); err != nil || len(dropped) == 0 {
		t.Errorf("without the pack's predicates the reference is dropped: %v, %v", err, dropped)
	}
	pred, err := os.ReadFile("testdata/enchantment/arrow_ammo_predicate.json")
	if err != nil {
		t.Fatal(err)
	}
	def, dropped, err = DecodeEnchantmentWith("pk:ref", data, func(name string) ([]byte, bool) {
		return pred, name == "pack:arrow_ammo"
	})
	if err != nil || len(dropped) != 0 {
		t.Fatalf("reference: %v, dropped %v", err, dropped)
	}
	req := def.Effects.ProjectilePiercing[0].Requires
	if req == nil || req.Kind != registry.EnchCondAllOf || len(req.Terms) != 1 || req.Terms[0].Kind != registry.EnchCondMatchTool {
		t.Errorf("resolved requirement = %+v", req)
	}
}

func TestDecodeEnchantmentLootRequirements(t *testing.T) {
	t.Parallel()
	effect := func(requirements string) []byte {
		return []byte(`{"description":{"text":"x"},"max_level":1,"weight":1,"anvil_cost":1,
		"min_cost":{"base":1,"per_level_above_first":0},"max_cost":{"base":9,"per_level_above_first":0},
		"slots":["mainhand"],"supported_items":"#minecraft:enchantable/weapon",
		"effects":{"minecraft:damage":[{"effect":{"type":"minecraft:add","value":1},"requirements":` + requirements + `}]}}`)
	}
	for _, tc := range []struct {
		requirements string
		kept         bool
	}{
		{`{"type":"minecraft:entity_scores","entity":"this","scores":{"x":1}}`, true},
		{`{"type":"minecraft:entity_properties","entity":"attacker","predicate":{"minecraft:flags":{"is_sneaking":true}}}`, true},
		{`{"type":"minecraft:inverted","term":{"type":"minecraft:entity_scores","entity":"this","scores":{"x":1}}}`, true},
		{`{"type":"minecraft:location_check","predicate":{"dimension":"minecraft:the_end"}}`, true},
	} {
		def, dropped, err := DecodeEnchantmentWith("pk:loot", effect(tc.requirements), nil)
		if err != nil {
			t.Fatal(err)
		}
		if kept := len(def.Effects.Damage) == 1 && len(dropped) == 0; kept != tc.kept {
			t.Errorf("%s: kept = %v, dropped %v", tc.requirements, kept, dropped)
		}
	}
}

func TestDecodeEnchantmentUnknownConditionFails(t *testing.T) {
	_, _, err := DecodeEnchantmentWith("pk:x", []byte(`{"supported_items":"minecraft:bow","max_level":1,
		"effects":{"minecraft:damage":[{"effect":{"type":"minecraft:add","value":1},"requirements":{"type":"minecraft:no_such_condition"}}]}}`), nil)
	if err == nil || errors.Is(err, ErrUnsupported) {
		t.Errorf("error %v: want a rejection", err)
	}
}

func TestEnchantmentLegacyConditionKeyRefused(t *testing.T) {
	_, _, err := DecodeEnchantmentWith("pk:legacy", []byte(`{"description":{"text":"x"},"max_level":1,"weight":1,"anvil_cost":1,
		"min_cost":{"base":1,"per_level_above_first":0},"max_cost":{"base":9,"per_level_above_first":0},
		"slots":["mainhand"],"supported_items":"#minecraft:enchantable/weapon",
		"effects":{"minecraft:damage":[{"effect":{"type":"minecraft:add","value":1},
		"requirements":{"condition":"minecraft:entity_scores","entity":"this","scores":{"x":1}}}]}}`), nil)
	if err == nil || errors.Is(err, ErrUnsupported) || !strings.Contains(err.Error(), "No key type in MapLike[") {
		t.Fatalf("error %v: want the file refused with No key type", err)
	}
}

func TestDecodeEnchantmentPositionSourceNames(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		typ string
		ok  bool
	}{{"entity_position", true}, {"in_bounding_box", true}, {"minecraft:entity_position", false}, {"minecraft:in_bounding_box", false}} {
		raw := fmt.Sprintf(`{"supported_items":"minecraft:trident","max_level":3,"effects":{"minecraft:post_piercing_attack":[{"effect":{"type":"minecraft:spawn_particles","particle":"minecraft:flame","horizontal_position":{"type":%q},"vertical_position":{"type":%q},"horizontal_velocity":{},"vertical_velocity":{}}}]}}`, tc.typ, tc.typ)
		_, dropped, err := DecodeEnchantmentWith("example:pos", []byte(raw), nil)
		if (err == nil && len(dropped) == 0) != tc.ok {
			t.Errorf("%s: err %v, dropped %v, want ok=%t", tc.typ, err, dropped, tc.ok)
		}
	}
}

func TestDecodeEnchantmentGeneralEntityEffects(t *testing.T) {
	t.Parallel()
	wrap := func(effect string) []byte {
		return []byte(`{"supported_items":"minecraft:iron_sword","max_level":1,"effects":{"minecraft:post_attack":[{"enchanted":"attacker","affected":"victim","effect":` + effect + `}]}}`)
	}
	def, dropped, err := DecodeEnchantmentWith("pk:all", wrap(`{"type":"minecraft:all_of","effects":[
		{"type":"minecraft:apply_mob_effect","to_apply":["minecraft:slowness","weakness"],"min_duration":2,"max_duration":2,"min_amplifier":0,"max_amplifier":0},
		{"type":"minecraft:apply_mob_effect","to_apply":"#pk:debuffs","min_duration":3,"max_duration":3,"min_amplifier":1,"max_amplifier":1},
		{"type":"minecraft:apply_impulse","direction":[0,1,0],"coordinate_scale":[1,2,1],"magnitude":0.5},
		{"type":"minecraft:apply_impulse","direction":[1,0,0],"coordinate_scale":[1,1,1],"magnitude":1},
		{"type":"minecraft:summon_entity","entity":"#pk:minions","join_team":true},
		{"type":"minecraft:summon_entity","entity":["minecraft:zombie","skeleton"]}
	]}`), nil)
	if err != nil || len(dropped) != 0 {
		t.Fatalf("decode: err=%v dropped=%v", err, dropped)
	}
	all := def.Effects.PostAttack[0].Effect.AllOf
	if len(all) != 6 {
		t.Fatalf("all_of len = %d, want 6", len(all))
	}
	if !slices.Equal(all[0].MobEffect.Names, []string{"minecraft:slowness", "minecraft:weakness"}) {
		t.Errorf("mob effect list = %+v", all[0].MobEffect)
	}
	if all[1].MobEffect.Tag != "pk:debuffs" {
		t.Errorf("mob effect tag = %+v", all[1].MobEffect)
	}
	if all[2].ApplyImpulse.Direction != [3]float32{0, 1, 0} || all[3].ApplyImpulse.Direction != [3]float32{1, 0, 0} {
		t.Errorf("impulses = %+v, %+v", all[2].ApplyImpulse, all[3].ApplyImpulse)
	}
	if all[4].Summon.Tag != "pk:minions" || !all[4].Summon.JoinTeam {
		t.Errorf("summon tag = %+v", all[4].Summon)
	}
	if !slices.Equal(all[5].Summon.Entities, []string{"minecraft:zombie", "minecraft:skeleton"}) {
		t.Errorf("summon list = %+v", all[5].Summon)
	}
	for _, bad := range []string{
		`{"type":"minecraft:apply_mob_effect","to_apply":["#pk:debuffs"],"min_duration":1,"max_duration":1,"min_amplifier":0,"max_amplifier":0}`,
		`{"type":"minecraft:apply_mob_effect","to_apply":"minecraft:no_such_effect","min_duration":1,"max_duration":1,"min_amplifier":0,"max_amplifier":0}`,
		`{"type":"minecraft:summon_entity","entity":["#pk:minions"]}`,
		`{"type":"minecraft:summon_entity","entity":"minecraft:no_such_entity"}`,
	} {
		if _, _, err := DecodeEnchantmentWith("pk:bad", wrap(bad), nil); err == nil {
			t.Errorf("%s: decoded, want error", bad)
		}
	}
}
