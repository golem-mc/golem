package redstone

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// TestLeafTickBookedBeforePistonEventRunsFirst pushes a log from under a
// persistent leaf whose distance tick was booked before the piston's event:
// the tick runs ahead of the event in its game tick, so the leaf still sees the
// log and keeps distance 1 for one more tick.
// vanilla: ServerLevel.tick (block ticks, then runBlockEvents), LeavesBlock.tick
func TestLeafTickBookedBeforePistonEventRunsFirst(t *testing.T) {
	t.Parallel()
	srv, actor := servertest.Join(t, servertest.BlockTestConfig(), "Actor", servertest.OpsListing(t, "Actor"))
	servertest.HoldTicks(t, srv)

	servertest.Setblock(t, actor, 1, 64, 0, "piston[facing=up]")
	servertest.Setblock(t, actor, 1, 65, 0, "oak_log")
	servertest.Setblock(t, actor, 2, 65, 0, "oak_leaves[persistent=true,distance=1]")
	servertest.Setblock(t, actor, 2, 66, 0, "oak_leaves[persistent=true,distance=2]")
	servertest.Setblock(t, actor, 3, 66, 0, "oak_leaves[persistent=true,distance=3]")
	servertest.Setblock(t, actor, 1, 63, 0, "redstone_block")

	distance := func(y int32) string {
		_, props := servertest.StateProps(srv.BlockAt(2, y, 0))
		return props["distance"]
	}
	// Distances after each tick from a vanilla 26.3 server.
	want := [][2]string{{"1", "2"}, {"3", "2"}, {"3", "4"}, {"5", "1"}, {"2", "1"}}
	for i, w := range want {
		servertest.RunTicks(t, srv, 1)
		if got := [2]string{distance(65), distance(66)}; got != w {
			t.Errorf("tick %d: distances %v, want %v", i+1, got, w)
		}
	}
}

func TestBlockUpdateOrderAroundPistonsAndObservers(t *testing.T) {
	t.Parallel()
	srv, actor := servertest.Join(t, servertest.BlockTestConfig(), "Actor", servertest.OpsListing(t, "Actor"))
	servertest.HoldTicks(t, srv)

	type env struct {
		dz    int32
		set   func(x, y, z int32, block string)
		props func(x, y, z int32) (string, map[string]string)
	}
	rows := []struct {
		name string
		run  func(t *testing.T, e env)
	}{
		{"moving a log away updates the leaf distance", func(t *testing.T, e env) {
			e.set(1, 64, 0, "piston[facing=east]")
			e.set(2, 64, 0, "stone")
			e.set(3, 64, 0, "oak_log")
			e.set(3, 65, 0, "oak_leaves[persistent=true,distance=1]")
			servertest.RunTicks(t, srv, 1)
			e.set(0, 64, 0, "redstone_block")
			servertest.RunTicks(t, srv, 1)
			if _, props := e.props(3, 65, 0); props["distance"] != "1" {
				t.Fatalf("tick 1: distance = %q, want 1", props["distance"])
			}
			servertest.RunTicks(t, srv, 1)
			if _, props := e.props(3, 65, 0); props["distance"] != "7" {
				t.Errorf("tick 2: distance = %q, want 7 after log moved away", props["distance"])
			}
		}},
		{"wire placed below quasi power retracts the piston", func(t *testing.T, e env) {
			e.set(1, 64, 0, "stone")
			e.set(1, 65, 0, "redstone_block")
			e.set(0, 64, 0, "piston[facing=north]")
			servertest.AwaitTicks(t, srv, 3)
			actor.Settle()
			if _, props := e.props(0, 64, 0); props["extended"] != "true" {
				t.Fatalf("piston %v, want extended before the dust", props)
			}
			e.set(1, 65, 0, "redstone_wire")
			servertest.AwaitTicks(t, srv, 4)
			actor.Settle()
			name, props := e.props(0, 64, 0)
			if name != "minecraft:piston" || props["extended"] == "true" {
				t.Errorf("piston is %s %v, want retracted", name, props)
			}
		}},
		{"landed frosted ice melts", func(t *testing.T, e env) {
			e.set(2, 64, 0, "piston[facing=east]")
			e.set(3, 64, 0, "frosted_ice[age=3]")
			e.set(1, 64, 0, "redstone_block")
			servertest.AwaitTicks(t, srv, 4)
			actor.Settle()
			if name, _ := e.props(4, 64, 0); name != "minecraft:frosted_ice" && name != "minecraft:water" {
				t.Fatalf("destination holds %s, want the landed frosted ice", name)
			}
			servertest.AwaitTicks(t, srv, 180)
			actor.Settle()
			if name, _ := e.props(4, 64, 0); name != "minecraft:water" {
				t.Errorf("destination holds %s after 180 ticks, want water", name)
			}
		}},
		{"observer tick books its off edge before waking the front", func(t *testing.T, e env) {
			e.set(0, 64, 0, "observer[facing=north,powered=false]")
			e.set(0, 64, 1, "redstone_wire")
			e.set(1, 64, 2, "composter[level=6]")
			e.set(1, 64, 1, "comparator[facing=south,mode=compare,powered=true]")
			servertest.RunTicks(t, srv, 4)
			e.set(0, 64, -1, "stone")
			servertest.RunTicks(t, srv, 2)
			if _, powered := servertest.ObserverPowerAt(srv, 0, 64, e.dz); !powered {
				t.Fatal("tick 2: observer did not power on")
			}
			servertest.RunTicks(t, srv, 2)
			if _, props := e.props(1, 64, 1); props["powered"] != "true" {
				t.Errorf("tick 4: comparator powered = %q, want true", props["powered"])
			}
		}},
	}
	for i, row := range rows {
		dz := int32(i+1) * 20
		t.Run(row.name, func(t *testing.T) {
			row.run(t, env{
				dz:  dz,
				set: func(x, y, z int32, block string) { servertest.Setblock(t, actor, x, y, z+dz, block) },
				props: func(x, y, z int32) (string, map[string]string) {
					return servertest.StateProps(srv.BlockAt(x, y, z+dz))
				},
			})
		})
	}
}
