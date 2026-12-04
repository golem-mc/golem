package entity

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/registry"
)

func TestAMobWalksAtThePaceItsAttributeSquaresTo(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	w := newTestWorld()
	floor(w, -40, -40, 40, 40, 63, stone)

	zombie := aimless(NewMob(TypeZombie, 1, 0.5, 64, 0.5, 1))
	// Keep a player nearby to prevent hostile despawn during the measured walk.
	watcher := Player{X: 10.5, Y: 64, Z: 0.5}
	target := 20.5
	zombie.seekTo(w, target, 64, 0.5, 1.0, 0)
	for range 30 {
		zombie.Tick(w, []Player{watcher})
	}
	was := zombie.X
	for range 40 {
		zombie.Tick(w, []Player{watcher})
	}
	perTick := (zombie.X - was) / 40
	if want := 0.23 * 0.23 / (1 - slipperiness*airDrag); math.Abs(perTick-want) > 0.002 {
		t.Errorf("the zombie's steady walk = %v a tick, want the vanilla %v", perTick, want)
	}
}

func TestBlockExtentReadsTheModelledShapes(t *testing.T) {
	state := func(name string, props map[string]string) uint16 {
		t.Helper()
		s, ok := registry.FindState(name, props)
		if !ok {
			t.Fatalf("no state %s %v", name, props)
		}
		return s
	}
	for _, tc := range []struct {
		name  string
		props map[string]string
		want  float64
	}{
		{"minecraft:oak_fence", nil, 1.5},
		{"minecraft:cobblestone_wall", nil, 1.5},
		{"minecraft:oak_fence_gate", map[string]string{"open": "false"}, 1.5},
		{"minecraft:oak_fence_gate", map[string]string{"open": "true"}, 0},
		{"minecraft:chest", nil, 14.0 / 16},
		{"minecraft:lantern", nil, 9.0 / 16},
		{"minecraft:candle", map[string]string{"candles": "3"}, 6.0 / 16},
		{"minecraft:iron_chain", map[string]string{"axis": "x"}, 9.5 / 16},
		{"minecraft:creeper_head", nil, 0.5},
		{"minecraft:stone", nil, 1},
		{"minecraft:farmland", nil, 15.0 / 16},
		{"minecraft:white_carpet", nil, 1.0 / 16},
		{"minecraft:soul_sand", nil, 14.0 / 16},
		{"minecraft:torch", nil, 0},
	} {
		if got := blockExtent(state(tc.name, tc.props)); got != tc.want {
			t.Errorf("blockExtent(%s %v) = %v, want %v", tc.name, tc.props, got, tc.want)
		}
	}
}

func TestAMobSlidesFarthestOnIce(t *testing.T) {
	for _, tc := range []struct {
		block    string
		min, max float64
	}{
		{"minecraft:stone", 0.8, 0.95},
		{"minecraft:slime_block", 0.5, 0.65},
		{"minecraft:ice", 3.4, 4.0},
		{"minecraft:blue_ice", 3.85, 4.3},
	} {
		w := newTestWorld()
		floor(w, -40, -40, 40, 40, 63, defaultState(t, tc.block))
		cow := aimless(NewMob(TypeCow, 1, 0.5, 64, 0.5, 1))
		cow.Tick(w, nil)
		cow.Tick(w, nil)
		cow.VX = 0.4
		was := cow.X
		for range 60 {
			cow.Tick(w, nil)
		}
		if got := cow.X - was; got < tc.min || got > tc.max {
			t.Errorf("slide on %s = %v blocks, want within [%v, %v]", tc.block, got, tc.min, tc.max)
		}
	}
}
