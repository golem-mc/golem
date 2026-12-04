package entity

import (
	"math/rand"
	"testing"
)

func TestAnOrbInDeepWaterRisesOnVanillasDrift(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	water := defaultState(t, "minecraft:water")
	w := newTestWorld()
	w.set(0, 62, 0, stone)
	w.set(0, 63, 0, water)
	w.set(0, 64, 0, water)

	o := NewOrb(7, 0.5, 63, 0.5, 0, 0, 0, 3, 1)
	o.Rand = rand.New(rand.NewSource(1))
	o.Step(w, nil, nil)
	if !closeEnough(o.VY, fluidRise*orbAirDrag) {
		t.Errorf("vy after one tick in water = %v, want %v (the rise through the air's drag)", o.VY, fluidRise*orbAirDrag)
	}
	if !closeEnough(o.Y, 63+fluidRise) {
		t.Errorf("y after one tick in water = %v, want %v (carried by the rise)", o.Y, 63+fluidRise)
	}
	vyTwo := (fluidRise + fluidRise*orbAirDrag) * orbAirDrag
	o.Step(w, nil, nil)
	if !closeEnough(o.VY, vyTwo) {
		t.Errorf("vy after two ticks in water = %v, want %v", o.VY, vyTwo)
	}
	vyThree := (fluidRise + vyTwo) * orbAirDrag
	o.Step(w, nil, nil)
	if !closeEnough(o.VY, vyThree) {
		t.Errorf("vy after three ticks in water = %v, want %v", o.VY, vyThree)
	}

	high := o.Y
	for range 300 {
		o.Step(w, nil, nil)
		if o.Y > high {
			high = o.Y
		}
	}
	if high < 63.75 {
		t.Errorf("the highest of the orb's 300 ticks = %v, want the bob up at the surface the drift carries it to", high)
	}
}

func TestAnOrbInLavaBouncesUpAndBurnsUp(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	lava := defaultState(t, "minecraft:lava")
	w := newTestWorld()
	w.set(0, 62, 0, stone)
	w.set(0, 63, 0, lava)

	o := NewOrb(7, 0.5, 63, 0.5, 0, 0, 0, 3, 1)
	o.Rand = rand.New(rand.NewSource(1))
	events := o.Step(w, nil, nil)
	if !closeEnough(o.VY, float64(float32(0.2))*orbAirDrag) {
		t.Errorf("vy after one tick in lava = %v, want the bounce's two tenths through the air's drag", o.VY)
	}
	if !closeEnough(o.Y, 63+float64(float32(0.2))) {
		t.Errorf("y after one tick in lava = %v, want it thrown up off the floor", o.Y)
	}
	if o.Health != 1 {
		t.Errorf("health after one tick in lava = %d, want 1 (four of the five spent)", o.Health)
	}
	var burned bool
	for _, ev := range events {
		if ev.Kind == OrbBurned {
			burned = true
		}
		if ev.Kind == OrbExpired {
			t.Error("the first tick of lava spent the orb, want it holding on with one point left")
		}
	}
	if !burned {
		t.Error("the first tick of lava played no burn, want the sound the vanilla orb asks for of every hurt")
	}

	events = o.Step(w, nil, nil)
	if !o.Dead {
		t.Fatal("the orb survived two ticks of lava, want it burned up")
	}
	var expired bool
	burned = false
	for _, ev := range events {
		switch ev.Kind {
		case OrbExpired:
			expired = true
		case OrbBurned:
			burned = true
		}
	}
	if !expired {
		t.Error("the orb's death by lava carried no expiry, want the body taken out of the world")
	}
	if !burned {
		t.Error("the orb's death by lava played no burn, want the fizz vanilla plays for it")
	}
}

func TestAnOrbFollowsByFeetDistance(t *testing.T) {
	players := []OrbPlayer{{X: 7.98, Y: 63.3, Z: 0, EntityID: 1}}
	o := NewOrb(7, 0, 64, 0, 0, 0, 0, 3, 1)
	o.followNearbyPlayer(players)
	if o.VX != 0 || o.followingKnown {
		t.Errorf("the orb follows a player whose feet stand out of range (vx %v)", o.VX)
	}

	o.followingKnown, o.followingID = true, 1
	o.followNearbyPlayer(players)
	if o.VX != 0 || o.followingKnown {
		t.Errorf("the orb keeps a follower whose feet stand out of range (vx %v)", o.VX)
	}

	players[0].Y = 64
	o.followNearbyPlayer(players)
	if o.VX <= 0 {
		t.Errorf("the orb ignores a player whose feet stand within range (vx %v)", o.VX)
	}
}
