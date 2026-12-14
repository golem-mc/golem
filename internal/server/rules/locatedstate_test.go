package rules

import (
	"math/rand"
	"testing"

	"github.com/golem-mc/golem/registry"
)

func soulBody(onGround bool, moving bool) *LootEntity {
	facts := LootFacts{Flags: LootEntityFlags{OnGround: onGround}, TickCount: 5}
	if moving {
		facts.Movement = [3]float64{0.1, 0, 0}
	}
	return &LootEntity{Type: "minecraft:player", Facts: func() LootFacts { return facts },
		Place: &LootPlace{OnGround: onGround}}
}

func soulContext(block registry.Block, body *LootEntity) *EnchContext {
	return &EnchContext{Rand: rand.New(rand.NewSource(1)), Body: body, World: oneBlock(block.DefaultState())}
}

func attributeActions(actions []LocatedAction) (n, became int) {
	for _, a := range actions {
		if a.Entry.Attribute != nil {
			n++
			if a.Became {
				became++
			}
		}
	}
	return n, became
}

func TestLocatedStateRestartsOnAChangedStack(t *testing.T) {
	var state LocatedState
	ctx := soulContext(registry.BlockSoulSand, soulBody(true, true))
	state.Step("feet", enchantedStack(t, "minecraft:iron_boots", "minecraft:soul_speed", 1), ctx, true)
	apply, remove := state.Step("feet", enchantedStack(t, "minecraft:iron_boots", "minecraft:soul_speed", 2), ctx, true)
	if n, became := attributeActions(apply); n != 2 || became != 2 {
		t.Errorf("after the swap: %d entries, %d new; want 2, 2", n, became)
	}
	if n, _ := attributeActions(remove); n != 2 {
		t.Errorf("the swap removed %d entries, want 2", n)
	}
	_, remove = state.Step("feet", enchantedStack(t, "minecraft:iron_boots", "minecraft:unbreaking", 1), ctx, true)
	if n, _ := attributeActions(remove); n != 2 || !state.Empty() {
		t.Errorf("taking the enchantment off removed %d entries, state empty = %v", n, state.Empty())
	}
}

func TestLocatedStateIgnoresEmptyAllOf(t *testing.T) {
	t.Cleanup(func() { registry.ApplyPackEnchantments(nil) })
	registry.ApplyPackEnchantments(map[string]registry.EnchantmentDef{
		"minecraft:soul_speed": {
			Name:  "minecraft:soul_speed",
			Slots: []string{"feet"},
			Effects: registry.EnchantmentEffects{
				LocationChanged: []registry.EnchLocated{{
					Effect: registry.EnchEntityEffect{AllOf: []registry.EnchEntityEffect{}},
				}},
			},
		},
	})
	var state LocatedState
	stack := enchantedStack(t, "minecraft:iron_boots", "minecraft:soul_speed", 1)
	ctx := soulContext(registry.BlockStone, soulBody(true, false))
	for step := range 2 {
		apply, remove := state.Step("feet", stack, ctx, false)
		if len(apply) != 0 || len(remove) != 0 || !state.Empty() {
			t.Fatalf("step %d: apply=%d remove=%d empty=%v; want 0, 0, true", step, len(apply), len(remove), state.Empty())
		}
	}
}
