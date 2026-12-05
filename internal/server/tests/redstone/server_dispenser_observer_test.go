package redstone

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/server"
)

func containerObserverScene(t *testing.T, block string) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := servertest.AttachActor(t)
	srv.StopTick()

	servertest.Setblock(t, c, 0, 64, 4, block+"[facing=north]")
	servertest.Setblock(t, c, 0, 65, 4, "lever[face=floor,facing=north]")
	servertest.Setblock(t, c, 0, 64, 2, "redstone_wire[north=side,south=side]")
	servertest.Setblock(t, c, 0, 64, 1, "redstone_lamp")
	servertest.Setblock(t, c, 0, 64, 3, "observer[facing=south]")
	c.Settle()

	srv.TickPhysics(8)
	if _, powered := servertest.ObserverPowerAt(srv, 0, 64, 3); powered {
		t.Fatal("setup: the observer was already pulsing")
	}
	return srv, c
}

func followContainerObserverPulse(t *testing.T, srv *server.Server, c *servertest.Client) (sawPulse, lampOn, lampOff bool) {
	t.Helper()
	c.UseBlock(0, 65, 4)
	c.Settle()
	for range 12 {
		srv.TickPhysics(1)
		if _, powered := servertest.ObserverPowerAt(srv, 0, 64, 3); powered {
			sawPulse = true
		}
		if servertest.LampLitAt(srv, 0, 64, 1) {
			lampOn = true
		} else if lampOn {
			lampOff = true
		}
	}
	return sawPulse, lampOn, lampOff
}

func TestPoweringAContainerPulsesTheObserverFacingIt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, block string }{
		{"dropper", "minecraft:dropper"},
		{"dispenser", "minecraft:dispenser"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := containerObserverScene(t, tc.block)
			sawPulse, lampOn, lampOff := followContainerObserverPulse(t, srv, c)
			if !sawPulse {
				t.Error("powering the container never pulsed the observer watching it")
			}
			if !lampOn || !lampOff {
				t.Errorf("the lamp behind the observer lit=%v dark=%v, want it to light and go dark", lampOn, lampOff)
			}

			sawPulse, lampOn, lampOff = followContainerObserverPulse(t, srv, c)
			if !sawPulse {
				t.Error("unpowering the container never pulsed the observer watching it")
			}
			if !lampOn || !lampOff {
				t.Errorf("the lamp behind the observer lit=%v dark=%v on the unpower edge", lampOn, lampOff)
			}
		})
	}
}
