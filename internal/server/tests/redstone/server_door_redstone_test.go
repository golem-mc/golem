package redstone

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/server"
)

func standDoor(t *testing.T, c *servertest.Client, x, z int32) {
	t.Helper()
	standDoorNamed(t, c, "oak_door", x, z)
}

func standDoorNamed(t *testing.T, c *servertest.Client, name string, x, z int32) {
	t.Helper()
	servertest.Setblock(t, c, x, 64, z, name+"[half=lower,facing=north,hinge=left,open=false,powered=false]")
	servertest.Setblock(t, c, x, 65, z, name+"[half=upper,facing=north,hinge=left,open=false,powered=false]")
}

func TestPoplarBlocksFollowRedstone(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"poplar_door", "poplar_trapdoor", "poplar_fence_gate"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.AttachActor(t)
			if name == "poplar_door" {
				standDoorNamed(t, c, name, 5, 0)
			} else {
				servertest.Setblock(t, c, 5, 64, 0, name+"[open=false,powered=false]")
			}
			for _, step := range []struct {
				source string
				open   string
			}{{"redstone_block", "true"}, {"air", "false"}} {
				servertest.Setblock(t, c, 4, 64, 0, step.source)
				servertest.ExpectBlockNamed(t, srv, 5, 64, 0, "minecraft:"+name,
					map[string]string{"open": step.open, "powered": step.open})
				if name == "poplar_door" {
					servertest.ExpectBlockNamed(t, srv, 5, 65, 0, "minecraft:"+name,
						map[string]string{"open": step.open, "powered": step.open})
				}
			}
		})
	}
}

func expectDoorOpen(t *testing.T, srv *server.Server, x, z int32, open bool) {
	t.Helper()
	expectDoorOpenNamed(t, srv, "minecraft:oak_door", x, z, open)
}

func expectDoorOpenNamed(t *testing.T, srv *server.Server, name string, x, z int32, open bool) {
	t.Helper()
	want := "false"
	if open {
		want = "true"
	}
	servertest.ExpectBlockNamed(t, srv, x, 64, z, name, map[string]string{"open": want, "powered": want})
	servertest.ExpectBlockNamed(t, srv, x, 65, z, name, map[string]string{"open": want, "powered": want})
}

func TestDustPointingIntoTheDoorOpensIt(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	standDoor(t, c, 5, 0)
	for x := int32(2); x <= 4; x++ {
		servertest.Setblock(t, c, x, 64, 0, "redstone_wire")
	}
	expectDoorOpen(t, srv, 5, 0, false)

	servertest.Setblock(t, c, 1, 64, 0, "redstone_torch")
	c.Settle()
	expectDoorOpen(t, srv, 5, 0, true)

	servertest.Setblock(t, c, 4, 64, 0, "air")
	c.Settle()
	expectDoorOpen(t, srv, 5, 0, false)
}

func TestTorchBesideTheDoorOpensIt(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	standDoor(t, c, 5, 0)
	servertest.Setblock(t, c, 4, 64, 0, "redstone_torch")
	c.Settle()
	expectDoorOpen(t, srv, 5, 0, true)
}

func TestLeverOnTheDoorFrameOpensIt(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	standDoor(t, c, 5, 0)
	servertest.Setblock(t, c, 6, 64, 0, "stone")
	servertest.Setblock(t, c, 7, 64, 0, "lever[face=wall,facing=east,powered=false]")
	expectDoorOpen(t, srv, 5, 0, false)

	c.MoveToGround(9.5, 64, 0.5, true)
	c.Settle()
	c.UseBlock(7, 64, 0)
	c.Settle()
	expectDoorOpen(t, srv, 5, 0, true)
}
