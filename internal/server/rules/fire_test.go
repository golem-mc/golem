package rules

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

type fireWorld struct {
	testWorld
}

func (fireWorld) VoidY() int32 { return 0 }

func TestFireSurvivesOnAFloorOrBesideFuel(t *testing.T) {
	planks := defaultState(t, "minecraft:oak_planks")
	stone := defaultState(t, "minecraft:stone")

	w := fireWorld{testWorld{}}
	w.set(0, 1, 0, stone)
	if !FireSurvivesAt(w, 0, 2, 0) {
		t.Error("fire on a stone floor was refused")
	}

	w = fireWorld{testWorld{}}
	w.set(1, 2, 0, planks)
	if !FireSurvivesAt(w, 0, 2, 0) {
		t.Error("fire leaning on planks was refused")
	}

	w = fireWorld{testWorld{}}
	w.set(1, 2, 0, stone)
	if FireSurvivesAt(w, 0, 2, 0) {
		t.Error("fire leaning on stone was allowed")
	}

	w = fireWorld{testWorld{}}
	w.set(0, 1, 0, defaultState(t, "minecraft:stone_slab"))
	if FireSurvivesAt(w, 0, 2, 0) {
		t.Error("fire on a bottom slab was allowed")
	}

	w = fireWorld{testWorld{}}
	w.set(0, 1, 0, defaultState(t, "minecraft:cake"))
	if FireSurvivesAt(w, 0, 2, 0) {
		t.Error("fire on a cake was allowed")
	}

	w = fireWorld{testWorld{}}
	w.set(0, -1, 0, stone)
	if FireSurvivesAt(w, 0, 0, 0) {
		t.Error("fire in the void was allowed")
	}
}

func TestFireStateForPlacement(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	planks := defaultState(t, "minecraft:oak_planks")
	soulSand := defaultState(t, "minecraft:soul_sand")
	plain := FireState
	soul := blocklogic.SoulFire
	leaningWest, ok := registry.FindState("minecraft:fire", map[string]string{"west": "true"})
	if !ok {
		t.Fatal("the block registry has no leaning fire")
	}

	w := fireWorld{testWorld{}}
	w.set(0, 1, 0, soulSand)
	w.set(1, 2, 0, planks)
	if got := FireStateForPlacement(w, 0, 2, 0); got != soul {
		t.Errorf("fire above soul sand = %s, want the soul fire", blockLabel(got))
	}

	w = fireWorld{testWorld{}}
	w.set(0, 1, 0, stone)
	if got := FireStateForPlacement(w, 0, 2, 0); got != plain {
		t.Errorf("fire above stone = %s, want the default", blockLabel(got))
	}

	w = fireWorld{testWorld{}}
	w.set(0, 1, 0, planks)
	if got := FireStateForPlacement(w, 0, 2, 0); got != plain {
		t.Errorf("fire above planks = %s, want the default", blockLabel(got))
	}

	w = fireWorld{testWorld{}}
	w.set(-1, 2, 0, planks)
	if got := FireStateForPlacement(w, 0, 2, 0); got != leaningWest {
		t.Errorf("fire beside a planks wall = %s, want the west lean", blockLabel(got))
	}

	w = fireWorld{testWorld{}}
	if got := FireStateForPlacement(w, 0, 2, 0); got != plain {
		t.Errorf("fire in the open air = %s, want the default", blockLabel(got))
	}
}

func blockLabel(state uint16) string {
	name, props, ok := registry.BlockStateName(state)
	if !ok {
		return "unknown"
	}
	if props == "" {
		return name
	}
	return name + " " + props
}
