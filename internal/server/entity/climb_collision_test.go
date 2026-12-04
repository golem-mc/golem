package entity

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// TestClimbLiftReadsTheCellAfterTheMove checks that the horizontal-collision
// lift to 0.2 asks onClimbable at the destination: entering a ladder cell
// against a wall lifts, and a ladder elsewhere does not.
func TestClimbLiftReadsTheCellAfterTheMove(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		startX  float64
		ladderX int32
		wantVY  float64
	}{
		{"enters", 0.95, 1, (0.2 - 0.08) * 0.98},
		{"ladder elsewhere", 0.95, 3, -0.048 * 0.98},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newTestWorld()
			floor(w, -2, -2, 4, 4, 63, defaultState(t, "minecraft:stone"))
			w.set(tc.ladderX, 64, 0, registry.MustState("minecraft:ladder", map[string]string{"facing": "west", "waterlogged": "false"}))
			w.set(2, 64, 0, defaultState(t, "minecraft:stone"))
			w.set(2, 65, 0, defaultState(t, "minecraft:stone"))
			m := NewMob(TypeChicken, 1, tc.startX, 64, 0.5, 1)
			m.SetAttributes(m.BuildAttributes(nbt.List{}))
			m.OnGround = true
			m.VX = 1
			m.step(w, nil, nil)
			if !m.horizontalCollision {
				t.Fatal("the mob did not hit the wall")
			}
			if math.Abs(m.VY-tc.wantVY) > 1e-6 {
				t.Fatalf("VY=%g, want %g", m.VY, tc.wantVY)
			}
		})
	}
}
