package entity

import (
	"testing"
)

func sunWorld() testWorld {
	w := newTestWorld()
	w.burn = true
	w.bright = true
	w.sky = 15
	w.darken = 0
	return w
}

func roofOver(w testWorld, x0, x1, z0, z1 int32, t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	for x := x0; x <= x1; x++ {
		for z := z0; z <= z1; z++ {
			w.set(x, 66, z, stone)
		}
	}
	for x := x0; x <= x1; x++ {
		for z := z0; z <= z1; z++ {
			switch {
			case x == x0 || x == x1 || z == z0 || z == z1:
				w.shade(x, 64, z, 14)
				w.shade(x, 65, z, 14)
			case x == x0+1 || x == x1-1 || z == z0+1 || z == z1-1:
				w.shade(x, 64, z, 13)
				w.shade(x, 65, z, 13)
			default:
				w.shade(x, 64, z, 12)
				w.shade(x, 65, z, 12)
			}
		}
	}
}

func hideSpot(w testWorld, x, y, z int32) bool {
	return !canSeeSkyAt(w, x, y, z) && monsterWalkTargetValue(w, x, y, z) < 0
}

func TestABurningSkeletonFleesToTheShadeOfARoof(t *testing.T) {
	w := sunWorld()
	for x := int32(-14); x <= 20; x++ {
		for z := int32(-6); z <= 6; z++ {
			w.set(x, 63, z, defaultState(t, "minecraft:stone"))
		}
	}
	roofOver(w, 4, 8, -2, 2, t)

	s := NewMob(TypeSkeleton, 1, 0.5, 64, 0.5, 3)
	s.FireTicks = burnSeconds * 20

	inShade := false
	for range 120 {
		s.Tick(w, nil)
		c := s.cell()
		if c.X >= 4 && c.X <= 8 && c.Z >= -2 && c.Z <= 2 && hideSpot(w, c.X, c.Y, c.Z) {
			inShade = true
			break
		}
	}
	if !inShade {
		t.Fatalf("a burning skeleton beside the shade of a roof never took it, standing at (%v, %v, %v)",
			s.X, s.Y, s.Z)
	}
}

func TestASkeletonWithATargetOrWithoutFireNeverFlees(t *testing.T) {
	w := sunWorld()
	for x := int32(-6); x <= 20; x++ {
		for z := int32(-4); z <= 4; z++ {
			w.set(x, 63, z, defaultState(t, "minecraft:stone"))
		}
	}
	roofOver(w, 12, 16, -2, 2, t)

	hunted := NewMob(TypeSkeleton, 1, 0.5, 64, 0.5, 3)
	players := []Player{{X: 4.5, Y: 64, Z: 0.5, EntityID: 7, Huntable: true}}
	for range 100 {
		hunted.Tick(w, players)
		if hunted.TargetID == 7 {
			break
		}
	}
	if hunted.TargetID != 7 {
		t.Fatalf("the skeleton never took the player as its target, want the hunt named before the sun's fire")
	}

	hunted.FireTicks = burnSeconds * 20
	fled := false
	for range 200 {
		hunted.Tick(w, players)
		for _, g := range hunted.ai.running {
			if _, ok := g.Goal.(*fleeSunGoal); ok {
				fled = true
			}
		}
	}
	if fled {
		t.Error("a burning skeleton with a target fled the sun, want the hunt to hold it")
	}
	if !hunted.nav.avoidSun {
		t.Error("a hunting skeleton's navigation was never told to avoid the sun, want the restriction's mode up")
	}

	calmWorld := sunWorld()
	calmWorld.burn = false
	for x := int32(-6); x <= 20; x++ {
		for z := int32(-4); z <= 4; z++ {
			calmWorld.set(x, 63, z, defaultState(t, "minecraft:stone"))
		}
	}
	roofOver(calmWorld, 8, 12, -2, 2, t)
	calm := NewMob(TypeSkeleton, 2, 0.5, 64, 0.5, 3)
	fled = false
	for range 200 {
		calm.Tick(calmWorld, nil)
		for _, g := range calm.ai.running {
			if _, ok := g.Goal.(*fleeSunGoal); ok {
				fled = true
			}
		}
	}
	if fled {
		t.Error("a skeleton the daylight never lit fled the sun, want it standing")
	}
	if !calm.nav.avoidSun {
		t.Error("an unlit skeleton's navigation was never told to avoid the sun, want the restriction's mode up")
	}
	if calm.FireTicks != 0 {
		t.Errorf("the unlit skeleton's fire ticks = %d, want the burn's gate to have kept it out", calm.FireTicks)
	}
}
