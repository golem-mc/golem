package entity

import (
	"math/rand"
	"testing"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

func fallTick(t *testing.T, w World, x, y, z float64, state uint16) (*FallingBlock, []FallingEvent) {
	t.Helper()
	f := NewFallingBlock(1, x, y, z, 0, 0, 0, state, 1)
	var events []FallingEvent
	for i := 0; !f.Dead && i < 1000; i++ {
		events = f.Step(w)
	}
	if !f.Dead {
		t.Fatal("the body never came to rest")
	}
	return f, events
}

func TestALandingPlacesItsBlock(t *testing.T) {
	w := newTestWorld()
	sand := registry.BlockStates["minecraft:sand"]
	stone := registry.BlockStates["minecraft:stone"]
	w.set(4, 63, 2, stone)

	f, events := fallTick(t, &w, 4.5, 64.5, 2.5, sand)
	if !f.Dead {
		t.Fatal("a landed body is not dead")
	}
	if len(events) != 1 || events[0].Kind != FallingLanded {
		t.Fatalf("events = %v, want one landing", events)
	}
	if events[0].X != 4 || events[0].Y != 64 || events[0].Z != 2 {
		t.Errorf("landing at (%d, %d, %d), want (4, 64, 2)", events[0].X, events[0].Y, events[0].Z)
	}
	if events[0].State != sand {
		t.Errorf("landing state = %d, want %d (sand)", events[0].State, sand)
	}
}

func TestAConcretePowderSetsAsConcrete(t *testing.T) {
	powder := registry.BlockStates["minecraft:white_concrete_powder"]
	concrete := registry.BlockStates["minecraft:white_concrete"]
	stone := registry.BlockStates["minecraft:stone"]

	t.Run("in the water it lands in", func(t *testing.T) {
		w := newTestWorld()
		w.set(4, 63, 2, stone)
		w.set(4, 64, 2, registry.AllStates["minecraft:water"][0].ID)
		_, events := fallTick(t, &w, 4.5, 65.0, 2.5, powder)
		if len(events) != 1 || events[0].State != concrete {
			t.Fatalf("events = %v, want one landing of white concrete", events)
		}
	})

	t.Run("beside the water it lands next to", func(t *testing.T) {
		w := newTestWorld()
		w.set(4, 63, 2, stone)
		w.set(3, 64, 2, registry.AllStates["minecraft:water"][0].ID)
		_, events := fallTick(t, &w, 4.5, 64.5, 2.5, powder)
		if len(events) != 1 || events[0].State != concrete {
			t.Fatalf("events = %v, want one landing of white concrete", events)
		}
	})

	t.Run("dry it sets as itself", func(t *testing.T) {
		w := newTestWorld()
		w.set(4, 63, 2, stone)
		_, events := fallTick(t, &w, 4.5, 64.5, 2.5, powder)
		if len(events) != 1 || events[0].State != powder {
			t.Fatalf("events = %v, want one landing of the powder itself", events)
		}
	})

	t.Run("on a waterlogged block below", func(t *testing.T) {
		stair, ok := registry.FindState("minecraft:oak_stairs", map[string]string{"facing": "east", "waterlogged": "true"})
		if !ok {
			t.Fatal("no waterlogged oak stair")
		}
		w := newTestWorld()
		w.set(4, 63, 2, stair)
		_, events := fallTick(t, &w, 4.5, 64.5, 2.5, powder)
		if len(events) != 1 || events[0].State != powder {
			t.Fatalf("events = %v, want one landing of the powder itself", events)
		}
	})
}

func rollRand(hit bool) *rand.Rand {
	for s := int64(1); ; s++ {
		draw := rand.New(rand.NewSource(s)).Float64()
		if (hit && draw < 0.05) || (!hit && draw > 0.5) {
			return rand.New(rand.NewSource(s))
		}
	}
}

func TestAnAnvilsFallWearsIt(t *testing.T) {
	stone := registry.BlockStates["minecraft:stone"]

	drive := func(t *testing.T, state uint16, y float64, r *rand.Rand) (*FallingBlock, []FallingEvent) {
		t.Helper()
		w := newTestWorld()
		w.set(4, 63, 2, stone)
		f := NewFallingBlock(1, 4.5, y, 2.5, 0, 0, 0, state, 1)
		f.SetHurtsEntities(2.0, 40)
		f.Rand = r
		var events []FallingEvent
		for i := 0; !f.Dead && i < 1000; i++ {
			events = f.Step(&w)
		}
		if !f.Dead {
			t.Fatal("the body never came to rest")
		}
		var placed []FallingEvent
		for _, ev := range events {
			if ev.Kind != FallingHurt {
				placed = append(placed, ev)
			}
		}
		return f, placed
	}

	t.Run("a hard fall steps it down", func(t *testing.T) {
		anvil := registry.BlockStates["minecraft:anvil"]
		chipped := registry.BlockStates["minecraft:chipped_anvil"]
		_, events := drive(t, anvil, 66.0, rollRand(true))
		if len(events) != 1 || events[0].Kind != FallingLanded {
			t.Fatalf("events = %v, want one landing", events)
		}
		if events[0].State != chipped {
			t.Errorf("landed state = %d, want %d (chipped anvil)", events[0].State, chipped)
		}
	})

	t.Run("a missed roll leaves it", func(t *testing.T) {
		anvil := registry.BlockStates["minecraft:anvil"]
		_, events := drive(t, anvil, 66.0, rollRand(false))
		if len(events) != 1 || events[0].Kind != FallingLanded || events[0].State != anvil {
			t.Fatalf("events = %v, want one landing of the anvil itself", events)
		}
	})

	t.Run("a short fall rolls nothing", func(t *testing.T) {
		anvil := registry.BlockStates["minecraft:anvil"]
		_, events := drive(t, anvil, 64.5, rollRand(true))
		if len(events) != 1 || events[0].Kind != FallingLanded || events[0].State != anvil {
			t.Fatalf("events = %v, want one landing of the anvil itself", events)
		}
	})

	t.Run("a worn-out anvil shatters", func(t *testing.T) {
		damaged := registry.BlockStates["minecraft:damaged_anvil"]
		f, events := drive(t, damaged, 70.0, rollRand(true))
		if !f.CancelDrop {
			t.Fatal("a shattered anvil's fall does not cancel its drop")
		}
		if len(events) != 1 || events[0].Kind != FallingBroken || events[0].State != damaged {
			t.Fatalf("events = %v, want only the break — no block placed, no item dropped", events)
		}
	})

	t.Run("a fall that is no anvil's wears nothing", func(t *testing.T) {
		sand := registry.BlockStates["minecraft:sand"]
		_, events := drive(t, sand, 70.0, rollRand(true))
		if len(events) != 1 || events[0].Kind != FallingLanded || events[0].State != sand {
			t.Fatalf("events = %v, want one landing of the sand itself", events)
		}
	})

	t.Run("the facing the wear carries over", func(t *testing.T) {
		eastAnvil, ok := registry.FindState("minecraft:anvil", map[string]string{"facing": "east"})
		if !ok {
			t.Fatal("no anvil state facing east")
		}
		_, events := drive(t, eastAnvil, 66.0, rollRand(true))
		if len(events) != 1 || events[0].Kind != FallingLanded {
			t.Fatalf("events = %v, want one landing", events)
		}
		name, props, _ := registry.BlockStateName(events[0].State)
		if name != "minecraft:chipped_anvil" {
			t.Errorf("landed block = %s, want chipped_anvil", name)
		}
		if got := registry.ParseStateProps(props)["facing"]; got != "east" {
			t.Errorf("landed facing = %q, want east", got)
		}
	})
}

func TestAFallHurtsWhatItLandsOn(t *testing.T) {
	anvil := registry.BlockStates["minecraft:anvil"]
	chipped := registry.BlockStates["minecraft:chipped_anvil"]

	// Force a missed wear roll to isolate damage from anvil degradation.
	hurting := func(state uint16) *FallingBlock {
		f := NewFallingBlock(1, 4.5, 64, 2.5, 0, 0, 0, state, 1)
		f.SetHurtsEntities(2.0, 40)
		f.Rand = rollRand(false)
		return f
	}

	t.Run("the fall's distance sets the damage", func(t *testing.T) {
		f := hurting(chipped)
		f.FallDistance = 6
		events := f.causeFallDamage()
		if len(events) != 1 || events[0].Kind != FallingHurt {
			t.Fatalf("events = %v, want one hurt", events)
		}
		if events[0].Damage != 10 {
			t.Errorf("damage = %g, want 10 (five blocks at two a block)", events[0].Damage)
		}
		if events[0].DamageType != rules.DamageTypeFallingAnvil {
			t.Errorf("type = %q, want %q", events[0].DamageType, rules.DamageTypeFallingAnvil)
		}
	})

	t.Run("the cap holds the damage down", func(t *testing.T) {
		f := hurting(chipped)
		f.FallDistance = 100
		events := f.causeFallDamage()
		if len(events) != 1 || events[0].Damage != 40 {
			t.Fatalf("events = %v, want one hurt of the anvil's forty cap", events)
		}
	})

	t.Run("the first block hurts nothing", func(t *testing.T) {
		f := hurting(anvil)
		f.FallDistance = 1
		if events := f.causeFallDamage(); len(events) != 0 {
			t.Fatalf("events = %v, want no hurt under the first block", events)
		}
	})

	t.Run("a body that carries no hurt reports nothing", func(t *testing.T) {
		f := NewFallingBlock(1, 4.5, 64, 2.5, 0, 0, 0, anvil, 1)
		f.FallDistance = 6
		if events := f.causeFallDamage(); len(events) != 0 {
			t.Fatalf("events = %v, want no hurt from a body that carries none", events)
		}
	})

	t.Run("a plain hurting block is the plain type", func(t *testing.T) {
		f := hurting(registry.BlockStates["minecraft:sand"])
		f.FallDistance = 6
		events := f.causeFallDamage()
		if len(events) != 1 || events[0].DamageType != rules.DamageTypeFallingBlock {
			t.Fatalf("events = %v, want one falling_block hurt", events)
		}
	})

	t.Run("a speleothem's fall is the stalactite type", func(t *testing.T) {
		f := hurting(registry.BlockStates["minecraft:pointed_dripstone"])
		f.FallDistance = 6
		events := f.causeFallDamage()
		if len(events) != 1 || events[0].DamageType != rules.DamageTypeFallingStalactite {
			t.Fatalf("events = %v, want one falling_stalactite hurt", events)
		}
	})
}

func TestEntityDropsRuleOffSilencesEveryDropSite(t *testing.T) {
	sand := registry.BlockStates["minecraft:sand"]
	for _, noDrops := range []bool{false, true} {
		w := newTestWorld()
		w.noDrops = noDrops
		want := 1
		if noDrops {
			want = 0
		}

		f := NewFallingBlock(1, 4.5, 1300, 2.5, 0, 0, 0, sand, 1)
		var events []FallingEvent
		for i := 0; i < fallingLifetimeTicks+1 && !f.Dead; i++ {
			events = f.Step(&w)
		}
		if !f.Dead || len(events) != want {
			t.Fatalf("noDrops=%v lifetime end: events = %v, dead = %v; want %d", noDrops, events, f.Dead, want)
		}

		w.set(4, 64, 2, registry.BlockStates["minecraft:stone"])
		w.set(4, 65, 2, registry.BlockStates["minecraft:torch"])
		f = NewFallingBlock(2, 4.5, 70, 2.5, 0, 0, 0, sand, 1)
		events = nil
		for i := 0; i < 40 && !f.Dead; i++ {
			events = f.Step(&w)
		}
		if !f.Dead || len(events) != 2*want {
			t.Fatalf("noDrops=%v failed landing: events = %v, dead = %v; want %d", noDrops, events, f.Dead, want)
		}
	}
}

func BenchmarkFallingBlockLandsInWater(b *testing.B) {
	slab := registry.MustState("minecraft:oak_slab", map[string]string{"type": "top", "waterlogged": "false"})
	w := newTestWorld()
	w.set(0, 63, 0, registry.BlockStates["minecraft:stone"])
	w.set(0, 64, 0, registry.MustState("minecraft:water", map[string]string{"level": "0"}))
	b.ReportAllocs()
	for range b.N {
		f := NewFallingBlock(1, 0.5, 66, 0.5, 0, 0, 0, slab, 1)
		for i := 0; !f.Dead && i < 1000; i++ {
			f.Step(&w)
		}
		if !f.Dead {
			b.Fatal("the body never came to rest")
		}
	}
}
