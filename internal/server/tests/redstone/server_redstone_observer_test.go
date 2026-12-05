package redstone

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/server"
)

func witnessObserverScene(t *testing.T, block, upper string) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := servertest.AttachActor(t)
	srv.StopTick()

	servertest.Setblock(t, c, 0, 64, 4, block)
	if upper != "" {
		servertest.Setblock(t, c, 0, 65, 4, upper)
	}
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

func followWitnessEdge(t *testing.T, srv *server.Server, c *servertest.Client, x, y, z int32, cell string) (pulseTicks int, lampOn, lampOff bool) {
	t.Helper()
	servertest.Setblock(t, c, x, y, z, cell)
	for range 14 {
		srv.TickPhysics(1)
		if _, powered := servertest.ObserverPowerAt(srv, 0, 64, 3); powered {
			pulseTicks++
		}
		if servertest.LampLitAt(srv, 0, 64, 1) {
			lampOn = true
		} else if lampOn {
			lampOff = true
		}
	}
	return pulseTicks, lampOn, lampOff
}

func TestRedstoneDrivenBlocksPulseTheObserverWatchingThem(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, block, upper string }{
		{"redstone lamp", "redstone_lamp", ""},
		{"oak door", "oak_door[half=lower,facing=north,hinge=left,open=false,powered=false]",
			"oak_door[half=upper,facing=north,hinge=left,open=false,powered=false]"},
		{"oak trapdoor", "oak_trapdoor[facing=north,half=bottom,open=false,powered=false]", ""},
		{"oak fence gate", "oak_fence_gate[facing=north,in_wall=false,open=false,powered=false]", ""},
		{"hopper", "hopper[facing=down,enabled=true]", ""},
		{"bell", "bell[facing=north,attachment=floor,powered=false]", ""},
		{"note block", "note_block[instrument=harp,note=0,powered=false]", ""},
		{"copper bulb", "copper_bulb[lit=false,powered=false]", ""},
		{"crafter", "crafter[orientation=north_up,triggered=false,crafting=false]", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := witnessObserverScene(t, tc.block, tc.upper)
			for _, edge := range []struct{ name, cell string }{
				{"power", "redstone_block"},
				{"unpower", "air"},
			} {
				pulseTicks, lampOn, lampOff := followWitnessEdge(t, srv, c, 0, 64, 5, edge.cell)
				if pulseTicks != 2 {
					t.Errorf("the %s edge showed the observer powered %d ticks, want a two-tick pulse", edge.name, pulseTicks)
				}
				if !lampOn || !lampOff {
					t.Errorf("the %s edge left the lamp behind the observer lit=%v dark=%v, want it to light and go dark", edge.name, lampOn, lampOff)
				}
			}
		})
	}
}

func TestTorchLitFlipsPulseTheObserverWatchingIt(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	srv.StopTick()

	servertest.Setblock(t, c, 0, 64, 4, "stone")
	servertest.Setblock(t, c, 0, 65, 4, "redstone_torch[lit=true]")
	servertest.Setblock(t, c, 1, 64, 4, "lever[face=wall,facing=east,powered=false]")
	servertest.Setblock(t, c, 1, 65, 4, "observer[facing=west]")
	c.Settle()

	srv.TickPhysics(8)
	if _, powered := servertest.ObserverPowerAt(srv, 1, 65, 4); powered {
		t.Fatal("setup: the observer was already pulsing")
	}

	for _, edge := range []struct{ name string }{
		{"going dark"},
		{"relighting"},
	} {
		c.UseBlock(1, 64, 4)
		c.Settle()
		pulseTicks := 0
		for range 10 {
			srv.TickPhysics(1)
			if _, powered := servertest.ObserverPowerAt(srv, 1, 65, 4); powered {
				pulseTicks++
			}
		}
		if pulseTicks != 2 {
			t.Errorf("%s: the observer showed powered %d ticks, want a two-tick pulse", edge.name, pulseTicks)
		}
	}
}

func TestPlayerRedstoneEdgesPulseTheObserverWatchingThem(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, block string
		press       func(srv *server.Server, c *servertest.Client)
		releases    bool
	}{
		{"lever", "lever[face=floor,facing=north,powered=false]", useWatched, false},
		{"oak button", "oak_button[face=floor,facing=north,powered=false]", useWatched, true},
		{"repeater", "repeater[facing=north,delay=1]", useWatched, false},
		{"stone pressure plate", "stone_pressure_plate[powered=false]", func(srv *server.Server, c *servertest.Client) {
			c.MoveToGround(0.5, 64, 4.5, true)
			c.Settle()
			srv.TickRedstoneTouch(1)
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.AttachActor(t)
			srv.StopTick()
			servertest.Setblock(t, c, 0, 64, 4, tc.block)
			servertest.Setblock(t, c, 1, 64, 4, "observer[facing=west]")
			c.Settle()
			srv.TickPhysics(8)
			if _, powered := servertest.ObserverPowerAt(srv, 1, 64, 4); powered {
				t.Fatal("setup: the observer was already pulsing")
			}

			tc.press(srv, c)
			if got := observerPulseTicks(srv); got != 2 {
				t.Errorf("press: the observer showed powered %d ticks, want a two-tick pulse", got)
			}
			if !tc.releases {
				return
			}
			srv.TickPhysics(19)
			if _, props := servertest.StateProps(srv.BlockAt(0, 64, 4)); props["powered"] != "true" {
				t.Fatal("the button let go before its 30 ticks")
			}
			srv.TickPhysics(1)
			if _, props := servertest.StateProps(srv.BlockAt(0, 64, 4)); props["powered"] != "false" {
				t.Fatal("the button is still pressed 30 ticks on")
			}
			if got := observerPulseTicks(srv); got != 2 {
				t.Errorf("release: the observer showed powered %d ticks, want a two-tick pulse", got)
			}
		})
	}
}

func useWatched(_ *server.Server, c *servertest.Client) {
	c.UseBlock(0, 64, 4)
	c.Settle()
}

func observerPulseTicks(srv *server.Server) int {
	n := 0
	for range 10 {
		srv.TickPhysics(1)
		if _, powered := servertest.ObserverPowerAt(srv, 1, 64, 4); powered {
			n++
		}
	}
	return n
}

func TestHandToggledDoorsPulseTheObserverWatchingThem(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	srv.StopTick()

	type cell struct{ x, y, z int32 }
	cases := []struct {
		name     string
		blocks   map[cell]string // written in y order below
		use      cell
		observer cell
	}{
		{"oak_trapdoor", map[cell]string{
			{-2, 64, -3}: "oak_trapdoor[facing=north,half=bottom,open=false]",
		}, cell{-2, 64, -3}, cell{-1, 64, -3}},
		{"oak_fence_gate", map[cell]string{
			{-2, 64, -1}: "oak_fence_gate[facing=north,open=false]",
		}, cell{-2, 64, -1}, cell{-1, 64, -1}},
		{"oak_door lower half watched", map[cell]string{
			{-2, 64, 1}: "oak_door[facing=north,half=lower,hinge=left,open=false]",
			{-2, 65, 1}: "oak_door[facing=north,half=upper,hinge=left,open=false]",
		}, cell{-2, 64, 1}, cell{-1, 64, 1}},
		{"oak_door upper half watched", map[cell]string{
			{-2, 64, 3}: "oak_door[facing=north,half=lower,hinge=left,open=false]",
			{-2, 65, 3}: "oak_door[facing=north,half=upper,hinge=left,open=false]",
		}, cell{-2, 64, 3}, cell{-1, 65, 3}},
	}
	for _, tc := range cases {
		for y := int32(64); y <= 65; y++ {
			for at, block := range tc.blocks {
				if at.y == y {
					servertest.Setblock(t, c, at.x, at.y, at.z, block)
				}
			}
		}
		servertest.Setblock(t, c, tc.observer.x, tc.observer.y, tc.observer.z, "observer[facing=west]")
	}
	c.Settle()
	srv.TickPhysics(8)

	for _, tc := range cases {
		if _, powered := servertest.ObserverPowerAt(srv, tc.observer.x, tc.observer.y, tc.observer.z); powered {
			t.Fatalf("%s setup: the observer was already pulsing", tc.name)
		}
		for _, edge := range []struct {
			name string
			open string
		}{{"opening", "true"}, {"closing", "false"}} {
			c.UseBlock(tc.use.x, tc.use.y, tc.use.z)
			c.Settle()
			if _, props := servertest.StateProps(srv.BlockAt(tc.use.x, tc.use.y, tc.use.z)); props["open"] != edge.open {
				t.Fatalf("%s %s: open=%s, want %s", tc.name, edge.name, props["open"], edge.open)
			}
			pulseTicks := 0
			for range 10 {
				srv.TickPhysics(1)
				if _, powered := servertest.ObserverPowerAt(srv, tc.observer.x, tc.observer.y, tc.observer.z); powered {
					pulseTicks++
				}
			}
			if pulseTicks != 2 {
				t.Errorf("%s %s: the observer showed powered %d ticks, want a two-tick pulse", tc.name, edge.name, pulseTicks)
			}
		}
	}
}

func TestObserverChainedDueSameTickPulsesAgain(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Actor", servertest.OpsListing(t, "Actor"))
	servertest.HoldTicks(t, srv)

	servertest.Setblock(t, c, 0, 64, 0, "observer[facing=south,powered=false]")
	servertest.Setblock(t, c, 0, 64, 1, "stone")
	servertest.Setblock(t, c, 0, 65, 0, "observer[facing=down,powered=false]")

	servertest.RunTicks(t, srv, 6)
	if _, powered := servertest.ObserverPowerAt(srv, 0, 65, 0); !powered {
		t.Errorf("tick 6: upper observer powered = false, want true")
	}
}
