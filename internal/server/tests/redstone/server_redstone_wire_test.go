package redstone

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
)

func TestPlacingWireConnectsTheWireAlreadyThere(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 5, 64, 5, "redstone_wire")
	c.Settle()
	servertest.PlaceFrom(c, "minecraft:redstone", 6, 4, 0, 6, 63, 5, protocol.FaceTop)
	c.Settle()

	servertest.ExpectBlockNamed(t, srv, 5, 64, 5, "minecraft:redstone_wire", map[string]string{"east": "side"})
	servertest.ExpectBlockNamed(t, srv, 6, 64, 5, "minecraft:redstone_wire", map[string]string{"west": "side"})
}

func TestPlacingCrestWireConnectsTheDustAtTheFoot(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 6, 64, 5, "stone")
	servertest.Setblock(t, c, 5, 64, 5, "redstone_wire")
	c.Settle()
	servertest.PlaceFrom(c, "minecraft:redstone", 6, 6, 0, 6, 64, 5, protocol.FaceTop)
	c.Settle()

	servertest.ExpectBlockNamed(t, srv, 5, 64, 5, "minecraft:redstone_wire", map[string]string{"east": "up"})
	servertest.ExpectBlockNamed(t, srv, 6, 65, 5, "minecraft:redstone_wire", map[string]string{"west": "side"})
}

func TestBreakingTheStepRemovesTheClimb(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 6, 64, 5, "stone")
	servertest.Setblock(t, c, 6, 65, 5, "redstone_wire")
	servertest.Setblock(t, c, 4, 64, 5, "redstone_wire")
	servertest.Setblock(t, c, 5, 64, 5, "redstone_wire[east=up]")
	c.Settle()

	servertest.Setblock(t, c, 6, 64, 5, "air")
	c.Settle()

	servertest.ExpectBlockNamed(t, srv, 5, 64, 5, "minecraft:redstone_wire", map[string]string{
		"east": "side", "north": "none", "south": "none", "west": "side",
	})
	servertest.ExpectBlockNamed(t, srv, 6, 65, 5, "minecraft:air", nil)
}

func TestClickingALoneDustTogglesItToACross(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 2, 64, 0, "redstone_wire")
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 2, 64, 0, "minecraft:redstone_wire",
		map[string]string{"north": "none", "south": "none", "east": "none", "west": "none"})

	c.UseBlock(2, 64, 0)
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 2, 64, 0, "minecraft:redstone_wire",
		map[string]string{"north": "side", "south": "side", "east": "side", "west": "side"})
}

func TestClickingAConnectedCrossLeavesTheWireAlone(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 1, 64, 0, "redstone_wire")
	servertest.Setblock(t, c, 3, 64, 0, "redstone_wire")
	servertest.Setblock(t, c, 2, 64, -1, "redstone_wire")
	servertest.Setblock(t, c, 2, 64, 1, "redstone_wire")
	servertest.Setblock(t, c, 2, 64, 0, "redstone_wire")
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 2, 64, 0, "minecraft:redstone_wire",
		map[string]string{"north": "side", "south": "side", "east": "side", "west": "side"})

	c.UseBlock(2, 64, 0)
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 2, 64, 0, "minecraft:redstone_wire",
		map[string]string{"north": "side", "south": "side", "east": "side", "west": "side"})

	c.SetCreativeSlot(player.HotbarSlot, servertest.ItemStack(t, "minecraft:stone", 1))
	c.PlaceBlock(2, 64, 0, protocol.FaceTop)
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 2, 65, 0, "minecraft:stone", nil)
}

func wireSides(t *testing.T, srv interface{ BlockAt(x, y, z int32) uint16 }, x, y, z int32) string {
	t.Helper()
	name, props := servertest.StateProps(srv.BlockAt(x, y, z))
	if name != "minecraft:redstone_wire" {
		t.Fatalf("block at (%d,%d,%d) is %q, want a wire", x, y, z, name)
	}
	short := map[string]string{"none": "n", "side": "s", "up": "u"}
	return short[props["north"]] + short[props["east"]] + short[props["south"]] + short[props["west"]]
}

func TestSetblockWireSidesFollowTheNeighboursAndTheGivenProperties(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	for i, tc := range []struct{ block, want string }{
		{"redstone_wire[east=side]", "ssss"},
		{"redstone_wire[north=side]", "ssss"},
		{"redstone_wire[north=side,south=side]", "ssss"},
		{"redstone_wire[east=up]", "suss"},
	} {
		x := int32(10 + 2*i)
		servertest.Setblock(t, c, x, 64, 5, tc.block)
		c.Settle()
		if got := wireSides(t, srv, x, 64, 5); got != tc.want {
			t.Errorf("%s placed as %s, want %s", tc.block, got, tc.want)
		}
	}
}

func TestDecayingWireWakeOrderPulsesSideBranch(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	const bx, by, bz int32 = 4, 70, 4
	servertest.Setblock(t, c, bx-1, by-1, bz-1, "stone")
	servertest.Setblock(t, c, bx, by-1, bz-1, "stone")
	servertest.Setblock(t, c, bx+1, by-1, bz-1, "stone")
	servertest.Setblock(t, c, bx, by-1, bz, "stone")
	servertest.Setblock(t, c, bx-1, by, bz, "stone")
	servertest.Setblock(t, c, bx-1, by, bz+1, "stone")

	servertest.Setblock(t, c, bx, by, bz, "redstone_block")
	servertest.Setblock(t, c, bx-1, by, bz-1, "redstone_wire")
	servertest.Setblock(t, c, bx, by, bz-1, "redstone_wire")
	servertest.Setblock(t, c, bx+1, by, bz-1, "redstone_wire")

	servertest.Setblock(t, c, bx-1, by+1, bz, "redstone_wire")
	servertest.Setblock(t, c, bx-1, by+1, bz+1, "repeater[delay=1,facing=north,locked=false,powered=false]")
	c.Settle()

	servertest.ExpectBlockNamed(t, srv, bx-1, by+1, bz+1, "minecraft:repeater", map[string]string{"powered": "false"})

	servertest.HoldTicks(t, srv)
	servertest.Setblock(t, c, bx, by, bz, "redstone_wire[east=none,north=side,power=0,south=none,west=up]")

	servertest.RunTicks(t, srv, 1)
	servertest.ExpectBlockNamed(t, srv, bx-1, by+1, bz+1, "minecraft:repeater", map[string]string{"powered": "false"})
	servertest.RunTicks(t, srv, 1)
	servertest.ExpectBlockNamed(t, srv, bx-1, by+1, bz+1, "minecraft:repeater", map[string]string{"powered": "true"})
	servertest.RunTicks(t, srv, 1)
	servertest.ExpectBlockNamed(t, srv, bx-1, by+1, bz+1, "minecraft:repeater", map[string]string{"powered": "true"})
	servertest.RunTicks(t, srv, 1)
	servertest.ExpectBlockNamed(t, srv, bx-1, by+1, bz+1, "minecraft:repeater", map[string]string{"powered": "false"})
}

func TestWirePowerDecayFollowsVanillaHashSetOrder(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		ox, oy, oz int32
		wantPulse  [6]bool
	}{
		{"quiet_at_110_-58_99", 104, -60, 98, [6]bool{false, false, false, false, false, false}},
		{"pulses_at_16_-57_11", 10, -59, 10, [6]bool{false, false, true, true, false, false}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.AttachActor(t)

			ox, oy, oz := tc.ox, tc.oy, tc.oz
			c.ChatCommand(fmt.Sprintf("forceload add %d %d %d %d", ox, oz, ox+13, oz+2))
			c.ChatCommand(fmt.Sprintf("fill %d %d %d %d %d %d air", ox, oy, oz, ox+13, oy+4, oz+2))
			c.Settle()

			set := func(dx, dy, dz int32, spec string) {
				servertest.Setblock(t, c, ox+dx, oy+dy, oz+dz, spec)
			}

			set(7, 1, 1, "blue_concrete")
			set(6, 1, 1, "blue_concrete")
			set(5, 0, 1, "blue_concrete")
			set(4, 0, 1, "blue_concrete")
			set(3, 0, 1, "blue_concrete")
			set(2, 0, 1, "note_block")
			set(1, 0, 1, "observer[facing=east]")
			set(8, 0, 1, "blue_concrete")
			set(9, 0, 1, "blue_concrete")
			set(10, 0, 1, "blue_concrete")
			set(11, 0, 1, "note_block")

			set(7, 2, 1, "redstone_wire")
			set(6, 2, 1, "redstone_wire")
			set(5, 1, 1, "redstone_wire")
			set(4, 1, 1, "redstone_wire")
			set(3, 1, 1, "redstone_wire")
			set(2, 1, 1, "redstone_wire")
			set(8, 1, 1, "redstone_wire")
			set(9, 1, 1, "redstone_wire")
			set(10, 1, 1, "redstone_wire")
			set(11, 1, 1, "redstone_wire")
			c.Settle()

			set(6, 2, 1, "redstone_block")
			c.Settle()
			servertest.HoldTicks(t, srv)
			servertest.RunTicks(t, srv, 5)
			servertest.ExpectBlockNamed(t, srv, ox+7, oy+2, oz+1, "minecraft:redstone_wire", map[string]string{"power": "15"})
			servertest.ExpectBlockNamed(t, srv, ox+1, oy+0, oz+1, "minecraft:observer", map[string]string{"powered": "false"})

			set(6, 2, 1, "redstone_wire[east=side,north=none,power=0,south=none,west=side]")
			for tick, wantObs := range tc.wantPulse {
				if tick > 0 {
					servertest.RunTicks(t, srv, 1)
				}
				obsWant := "false"
				if wantObs {
					obsWant = "true"
				}
				servertest.ExpectBlockNamed(t, srv, ox+2, oy+0, oz+1, "minecraft:note_block", map[string]string{"powered": "false"})
				servertest.ExpectBlockNamed(t, srv, ox+1, oy+0, oz+1, "minecraft:observer", map[string]string{"powered": obsWant})
			}
		})
	}
}
