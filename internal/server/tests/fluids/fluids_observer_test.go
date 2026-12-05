package fluids

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/server"
)

func followFluidObserverPulse(t *testing.T, srv *server.Server, ox, oy, oz, lx, ly, lz int32, ticks int) (pulseTicks int, lampOn, lampOff bool) {
	t.Helper()
	for range ticks {
		srv.TickPhysics(1)
		if _, powered := servertest.ObserverPowerAt(srv, ox, oy, oz); powered {
			pulseTicks++
		}
		if servertest.LampLitAt(srv, lx, ly, lz) {
			lampOn = true
		} else if lampOn {
			lampOff = true
		}
	}
	return pulseTicks, lampOn, lampOff
}

func TestWaterFlowingIntoTheWatchedCellPulsesTheObserver(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	srv.StopTick()

	servertest.Setblock(t, c, 9, 64, 3, "redstone_lamp")
	servertest.Setblock(t, c, 8, 64, 3, "observer[facing=west]")
	c.Settle()
	srv.TickPhysics(8)
	if _, powered := servertest.ObserverPowerAt(srv, 8, 64, 3); powered {
		t.Fatal("setup: the observer was already pulsing")
	}

	servertest.Setblock(t, c, 6, 64, 3, "water")
	c.Settle()
	pulseTicks, lampOn, lampOff := followFluidObserverPulse(t, srv, 8, 64, 3, 9, 64, 3, 16)

	if name, _ := servertest.StateProps(srv.BlockAt(7, 64, 3)); name != "minecraft:water" {
		t.Fatalf("the watched cell holds %s, want the water that flowed in", name)
	}
	if pulseTicks == 0 {
		t.Error("the water flowed into the watched cell without ever pulsing the observer")
	}
	if !lampOn || !lampOff {
		t.Errorf("the lamp behind the observer lit=%v dark=%v, want it to light and go dark on the pulse", lampOn, lampOff)
	}
}
