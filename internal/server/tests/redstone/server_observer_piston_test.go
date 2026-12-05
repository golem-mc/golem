package redstone

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/server"
)

// The observer a piston moves: a pushed or pulled observer fires one pulse at
// the position it lands on, lighting the dust behind its output for the
// observer's two game ticks. The landing books the pulse itself — the
// Block.updateFromNeighbourShapes the moving piston runs on the block it sets
// down calls the observer's own updateShape — so the face the observer
// watches never has to change.

// followMovedObserverPulse ticks until the moved observer lands at
// (observerX, 64, observerZ) and then follows it, reporting how many game
// ticks its powered state is high and whether the lamp at (lampX, 64, lampZ)
// was seen lit and later dark.
func followMovedObserverPulse(t *testing.T, srv *server.Server, observerX, observerZ, lampX, lampZ int32) (pulseTicks int, sawPulse, lampOn, lampOff bool) {
	t.Helper()
	for tick := 1; tick <= 24; tick++ {
		srv.TickPhysics(1)
		landed, powered := servertest.ObserverPowerAt(srv, observerX, 64, observerZ)
		if !landed {
			continue
		}
		sawPulse = true
		if powered {
			pulseTicks++
		}
		if servertest.LampLitAt(srv, lampX, 64, lampZ) {
			lampOn = true
		} else if lampOn {
			lampOff = true
		}
	}
	return pulseTicks, sawPulse, lampOn, lampOff
}

// TestMovedObserverPulsesAtItsNewPosition pushes an observer with a piston and
// pulls one with an extended sticky piston: either runs powered for two game
// ticks at the cell it lands on, lighting the dust behind its output and the
// lamp with it.
func TestMovedObserverPulsesAtItsNewPosition(t *testing.T) {
	t.Parallel()
	type place struct {
		x, y, z int32
		block   string
	}
	for _, tc := range []struct {
		name   string
		places []place
		x      int32
	}{
		{"pushed", []place{
			{5, 64, 5, "piston[facing=east]"},
			{6, 64, 5, "observer[facing=north]"},
			{7, 64, 6, "redstone_wire[north=side]"},
			{7, 64, 7, "redstone_lamp"},
			{5, 64, 6, "redstone_block"},
		}, 7},
		{"pulled", []place{
			{5, 64, 5, "sticky_piston[facing=east,extended=true]"},
			{6, 64, 5, "piston_head[facing=east,type=sticky]"},
			{7, 64, 5, "observer[facing=north]"},
			{6, 64, 6, "redstone_wire[north=side]"},
			{6, 64, 7, "redstone_lamp"},
		}, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.AttachActor(t)
			srv.StopTick()
			for _, p := range tc.places {
				servertest.Setblock(t, c, p.x, p.y, p.z, p.block)
			}
			pulseTicks, sawPulse, lampOn, lampOff := followMovedObserverPulse(t, srv, tc.x, 5, tc.x, 7)
			if !sawPulse {
				t.Fatal("the observer never reached its new position")
			}
			if pulseTicks != 2 {
				t.Errorf("the observer was powered for %d ticks, want the two-tick pulse", pulseTicks)
			}
			if !lampOn || !lampOff {
				t.Errorf("the lamp behind the output lit=%v dark=%v, want it to light and go dark again", lampOn, lampOff)
			}
		})
	}
}
