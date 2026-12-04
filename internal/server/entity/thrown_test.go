package entity

import (
	"testing"
)

func TestAThrownEggFliesWithGravityAndDrag(t *testing.T) {
	w := newTestWorld()
	e := NewThrown(1, ThrownEgg, 0, 64, 0, 0, 0, 1.5, 0, 3)

	e.Step(w, nil, nil)
	if !closeEnough(e.Z, 1.5*0.9900000095367432) {
		t.Errorf("after one tick the egg stands at z=%v, want the dragged velocity's share", e.Z)
	}
	if !closeEnough(e.VY, -0.03*0.9900000095367432) {
		t.Errorf("the fall after one tick = %v, want the gravity's own -0.03 under the drag", e.VY)
	}
	if !closeEnough(e.VZ, 1.5*0.9900000095367432) {
		t.Errorf("the flight after one tick = %v, want the drag's share of one and a half", e.VZ)
	}
	if e.Dead {
		t.Error("an egg thrown into open air broke")
	}
}

func TestAThrownEggBreaksOnTheBlockFaceItMeets(t *testing.T) {
	w := newTestWorld()
	stone := defaultState(t, "minecraft:stone")
	w.set(0, 63, 2, stone)
	w.set(0, 64, 2, stone)

	// Seed one keeps this egg from hatching so the break path runs by itself.
	e := NewThrown(1, ThrownEgg, 0, 64, 0, 0, 0, 1.5, 0, 1)
	var events []ThrownEvent
	e.Step(w, nil, nil)
	events = e.Step(w, nil, nil)

	if !e.Dead {
		t.Fatal("an egg thrown into a wall did not break")
	}
	if len(events) != 1 || events[0].Kind != ThrownBreak {
		t.Fatalf("the wall gave %#v, want one break event", events)
	}
	if !closeEnough(events[0].Z, 2) {
		t.Errorf("the egg broke at z=%v, want the wall's face", events[0].Z)
	}
	if !closeEnough(e.Z, 2) {
		t.Errorf("the broken egg stands at z=%v, want the face", e.Z)
	}
	if events[0].Chicks != 0 {
		t.Errorf("the egg hatched %d chicks off a roll that passed nothing", events[0].Chicks)
	}
}
