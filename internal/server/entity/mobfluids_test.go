package entity

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func pool(t *testing.T) (w testWorld, surface float64) {
	t.Helper()
	stone := defaultState(t, "minecraft:stone")
	water := defaultState(t, "minecraft:water")
	w = newTestWorld()
	floor(w, -3, -3, 3, 3, 63, stone)
	for y := int32(64); y <= 69; y++ {
		for x := int32(-2); x <= 2; x++ {
			for z := int32(-2); z <= 2; z++ {
				w.set(x, y, z, water)
			}
		}
	}
	for y := int32(64); y <= 72; y++ {
		for i := int32(-3); i <= 3; i++ {
			w.set(i, y, -3, stone)
			w.set(i, y, 3, stone)
			w.set(-3, y, i, stone)
			w.set(3, y, i, stone)
		}
	}
	return w, 69 + fluidOwnHeight(fluidCellOf(water))
}

func fallingColumn(t *testing.T, fluid string, wall bool) testWorld {
	t.Helper()
	falling, ok := registry.FindState(fluid, map[string]string{"level": "8"})
	if !ok {
		t.Fatalf("the block registry has no falling %s state", fluid)
	}
	stone := defaultState(t, "minecraft:stone")
	w := newTestWorld()
	for y := int32(60); y <= 63; y++ {
		w.set(0, y, 0, falling)
		if wall {
			w.set(1, y, 0, stone)
		}
	}
	w.set(0, 59, 0, stone)
	return w
}

func TestAFallingWaterColumnCarriesAMobDown(t *testing.T) {
	walled := aimless(NewMob(TypeSheep, 1, 0.5, 63, 0.5, 1))
	walled.Tick(fallingColumn(t, "minecraft:water", true), nil)
	if walled.VY >= 0 {
		t.Errorf("vy after one tick in a falling column against a wall = %v, want the current carrying it down", walled.VY)
	}
	if walled.Y >= 63 {
		t.Errorf("y after one tick in a falling column against a wall = %v, want it carried below where it started", walled.Y)
	}

	free := aimless(NewMob(TypeSheep, 2, 0.5, 63, 0.5, 1))
	free.updateMobFluids(fallingColumn(t, "minecraft:water", false))
	if free.VX != 0 || free.VY != 0 || free.VZ != 0 {
		t.Errorf("velocity after the fluid pass in a free-standing column = %v %v %v, want no current", free.VX, free.VY, free.VZ)
	}
}

func TestMobWaterSlowDown(t *testing.T) {
	for _, tc := range []struct {
		kind MobType
		want float64
	}{
		{TypePolarBear, 0.98},
		{TypeSkeletonHorse, 0.96},
		{TypeCow, 0.8},
	} {
		t.Run(tc.kind.Name(), func(t *testing.T) {
			m := NewMob(tc.kind, 1, 0.5, 66, 0.5, 1)
			if got := m.waterSlowDown(); got != tc.want {
				t.Errorf("waterSlowDown() = %v, want %v", got, tc.want)
			}
			w, _ := pool(t)
			m.updateMobFluids(w)
			if !m.InWater() {
				t.Fatal("mob must start in water")
			}
			m.VX, m.VY, m.VZ = 1, 0, -0.5
			m.travelInWater(w, nil, mobGravity, true, m.Y)
			want := float64(float32(tc.want))
			if !closeEnough(m.VX, want) || !closeEnough(m.VZ, -0.5*want) {
				t.Errorf("horizontal velocity = (%v, %v), want (%v, %v)", m.VX, m.VZ, want, -0.5*want)
			}
			if !closeEnough(m.X, 1.5) || !closeEnough(m.Z, 0) {
				t.Errorf("position = (%v, %v), want (1.5, 0): drag applies after movement", m.X, m.Z)
			}
			if !closeEnough(m.VY, -mobGravity/16) {
				t.Errorf("vertical velocity = %v, want %v", m.VY, -mobGravity/16)
			}
		})
	}
}

func TestWaterMovementEfficiencyAndDolphinsGraceSpeedAMobInWater(t *testing.T) {
	t.Parallel()
	stone := defaultState(t, "minecraft:stone")
	water := defaultState(t, "minecraft:water")
	w := newTestWorld()
	floor(w, -3, -3, 3, 3, 63, stone)
	for y := int32(64); y <= 66; y++ {
		for x := int32(-2); x <= 2; x++ {
			for z := int32(-2); z <= 2; z++ {
				w.set(x, y, z, water)
			}
		}
	}
	run := func(efficiency float64, grace bool) float64 {
		m := NewMob(TypeZombie, 1, 0.5, 64, 0.5, 1)
		m.SetAttributes(m.BuildAttributes(nbt.List{}))
		m.attrs.SetBase(registry.AttributeWaterMovementEfficiency, efficiency)
		if grace {
			m.effects.Add(effect.Instance{ID: registry.MobEffectDolphinsGrace, Duration: 100})
		}
		m.OnGround = true
		m.walk.dirX, m.walk.dirZ, m.walk.speed = 0, 1, 0.23
		m.updateMobFluids(w)
		if !m.InWater() {
			t.Fatal("the zombie must start in water")
		}
		m.travelInWater(w, nil, mobGravity, true, m.Y)
		return math.Hypot(m.VX, m.VZ)
	}
	for _, tc := range []struct {
		name       string
		efficiency float64
		grace      bool
		want       float64
	}{
		{"plain", 0, false, 0.23 * 0.98 * 0.02 * 0.8},
		{"efficiency 1", 1, false, 0.23 * 0.98 * 0.23 * 0.54600006},
		{"dolphins grace", 0, true, 0.23 * 0.98 * 0.02 * 0.96},
	} {
		if got := run(tc.efficiency, tc.grace); math.Abs(got-tc.want) > 1e-7 {
			t.Errorf("%s: horizontal speed after a tick = %v, want %v", tc.name, got, tc.want)
		}
	}
}
