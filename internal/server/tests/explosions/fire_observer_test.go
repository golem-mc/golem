package explosions

import (
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func fireWatchSetup(t *testing.T, observer string, ox, oy, oz, lx, ly, lz int32) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := servertest.AttachActor(t)
	srv.StopTick()
	servertest.SeedPhysics(t, srv, fireSeed)
	servertest.Setblock(t, c, lx, ly, lz, "redstone_lamp")
	servertest.Setblock(t, c, ox, oy, oz, observer)
	c.Settle()
	srv.TickPhysics(8)
	if _, powered := servertest.ObserverPowerAt(srv, ox, oy, oz); powered {
		t.Fatal("setup: the observer was already pulsing")
	}
	return srv, c
}

func awaitFirePulse(t *testing.T, srv *server.Server, step func(), happened func() bool, ox, oy, oz, lx, ly, lz int32) (pulsed, lampLit bool) {
	t.Helper()
	for range 4000 {
		step()
		if happened() {
			for range 9 {
				srv.TickPhysics(1)
				if _, powered := servertest.ObserverPowerAt(srv, ox, oy, oz); powered {
					pulsed = true
				}
				if servertest.LampLitAt(srv, lx, ly, lz) {
					lampLit = true
				}
			}
			return pulsed, lampLit
		}
	}
	t.Fatal("the change the observer watches never came")
	return false, false
}

func TestAFireSpreadingIntoTheWatchedCellPulsesTheObserver(t *testing.T) {
	t.Parallel()
	srv, c := fireWatchSetup(t, "observer[facing=west]", 8, 64, 3, 9, 64, 3)
	servertest.Setblock(t, c, 7, 65, 3, "oak_planks")
	servertest.Setblock(t, c, 6, 63, 3, "netherrack")
	servertest.Setblock(t, c, 6, 64, 3, "fire")
	c.Settle()
	srv.TickPhysics(8)
	if _, powered := servertest.ObserverPowerAt(srv, 8, 64, 3); powered {
		t.Fatal("setup: the observer was already pulsing")
	}

	pulsed, lamp := awaitFirePulse(t, srv, func() { srv.TickPhysics(1) },
		func() bool { return fireAge(srv.BlockAt(7, 64, 3)) >= 0 }, 8, 64, 3, 9, 64, 3)
	if !pulsed || !lamp {
		t.Errorf("the fire spread into the watched cell without a pulse: observer=%v lamp=%v", pulsed, lamp)
	}
}

const growthTickSpeed = 4000
