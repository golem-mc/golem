package redstone

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func TestLitDustPrimesTNTBesideTheBlockBelow(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 5, 64, 5, "stone")
	servertest.Setblock(t, c, 6, 64, 5, "stone")
	servertest.Setblock(t, c, 7, 64, 5, "stone")
	servertest.Setblock(t, c, 4, 65, 5, "redstone_block")
	servertest.Setblock(t, c, 5, 65, 5, "redstone_wire[east=side]")
	servertest.Setblock(t, c, 6, 65, 5, "redstone_wire[east=side,west=side]")
	servertest.Setblock(t, c, 7, 65, 5, "redstone_wire[west=side]")

	srv.StopTick()
	servertest.Setblock(t, c, 6, 64, 6, "tnt")
	c.Settle()

	if got := srv.BlockAt(6, 64, 6); got == registry.BlockStates["minecraft:tnt"] {
		t.Fatal("the TNT beside the strongly powered stone never primed")
	}
	var found bool
	for _, it := range srv.TNTsInDimension("minecraft:overworld") {
		if it.X == 6.5 && it.Y == 64 && it.Z == 6.5 {
			found = true
		}
	}
	if !found {
		t.Errorf("no primed TNT stood beside the stone: %v", srv.TNTsInDimension("minecraft:overworld"))
	}
}

func TestLeverThroughTheFloorLightsTheLampBelow(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 3, 64, 0, "stone")
	servertest.Setblock(t, c, 3, 63, 0, "redstone_lamp")
	servertest.Setblock(t, c, 3, 65, 0, "lever[face=floor,facing=north]")
	c.Settle()

	c.UseBlock(3, 65, 0)
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 3, 63, 0, "minecraft:redstone_lamp", map[string]string{"lit": "true"})
}

func TestPlayerPlacedLoneDustIsACross(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.PlaceFrom(c, "minecraft:redstone", 4, 5, 0, 4, 63, 6, protocol.FaceTop)

	servertest.ExpectBlockNamed(t, srv, 4, 64, 6, "minecraft:redstone_wire", map[string]string{
		"east": "side", "north": "side", "south": "side", "west": "side",
	})
}

func TestRemovingASourceDropsDustFedThroughABlock(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	servertest.HoldTicks(t, srv)

	servertest.Setblock(t, c, 4, 64, 5, "stone")
	servertest.Setblock(t, c, 4, 65, 5, "lever[face=floor,facing=north,powered=true]")
	servertest.Setblock(t, c, 5, 64, 5, "redstone_wire")
	servertest.Setblock(t, c, 6, 64, 5, "redstone_wire")
	servertest.Setblock(t, c, 7, 64, 5, "redstone_wire")
	servertest.Setblock(t, c, 6, 64, 4, "redstone_wire")
	servertest.Setblock(t, c, 8, 64, 5, "redstone_wire")
	servertest.Setblock(t, c, 8, 64, 6, "redstone_wire")
	servertest.Setblock(t, c, 7, 64, 6, "redstone_wire")
	c.Settle()

	cells := [][3]int32{
		{5, 64, 5}, {6, 64, 5}, {7, 64, 5}, {6, 64, 4},
		{8, 64, 5}, {8, 64, 6}, {7, 64, 6},
	}
	for _, p := range cells {
		if _, props := servertest.StateProps(srv.BlockAt(p[0], p[1], p[2])); props["power"] == "0" {
			t.Fatalf("setup: dust at %v never lit", p)
		}
	}

	servertest.Setblock(t, c, 4, 65, 5, "air")
	c.PumpTicks(srv, 25, func(int32, []byte) bool { return false })
	for _, p := range cells {
		name, props := servertest.StateProps(srv.BlockAt(p[0], p[1], p[2]))
		if name == "minecraft:redstone_wire" && props["power"] != "0" {
			t.Errorf("dust at %v has power %s after the lever went, want 0", p, props["power"])
		}
	}
}

func TestBreakingAPressedButtonReleasesTheBlockItHangsOn(t *testing.T) {
	t.Parallel()
	t.Run("wall", func(t *testing.T) {
		t.Parallel()
		srv, c := servertest.AttachActor(t)

		servertest.Setblock(t, c, 5, 64, 0, "stone")
		servertest.Setblock(t, c, 6, 64, 0, "redstone_wire")
		servertest.Setblock(t, c, 4, 64, 0, "oak_button[face=wall,facing=west,powered=false]")
		c.Settle()

		c.UseBlock(4, 64, 0)
		c.Settle()
		servertest.ExpectBlockNamed(t, srv, 6, 64, 0, "minecraft:redstone_wire", map[string]string{"power": "15"})

		servertest.Setblock(t, c, 4, 64, 0, "air")
		c.Settle()
		servertest.ExpectBlockNamed(t, srv, 6, 64, 0, "minecraft:redstone_wire", map[string]string{"power": "0"})
	})
	t.Run("ceiling", func(t *testing.T) {
		t.Parallel()
		srv, c := servertest.AttachActor(t)

		servertest.Setblock(t, c, 6, 64, 0, "stone")
		servertest.Setblock(t, c, 6, 65, 0, "redstone_wire")
		servertest.Setblock(t, c, 5, 65, 0, "stone")
		servertest.Setblock(t, c, 5, 64, 0, "oak_button[face=ceiling,facing=north,powered=false]")
		c.Settle()

		c.UseBlock(5, 64, 0)
		c.Settle()
		servertest.ExpectBlockNamed(t, srv, 6, 65, 0, "minecraft:redstone_wire", map[string]string{"power": "15"})

		servertest.Setblock(t, c, 5, 64, 0, "air")
		c.Settle()
		servertest.ExpectBlockNamed(t, srv, 6, 65, 0, "minecraft:redstone_wire", map[string]string{"power": "0"})
	})
}

func TestPoweredLinesShedTheirPower(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 3, 64, 0, "stone")
	servertest.Setblock(t, c, 3, 65, 0, "redstone_torch")
	servertest.Setblock(t, c, 3, 66, 0, "stone")
	servertest.Setblock(t, c, 3, 67, 0, "redstone_lamp")
	servertest.Setblock(t, c, 3, 68, 0, "stone")
	servertest.Setblock(t, c, 2, 64, 0, "lever[face=wall,facing=west]")
	servertest.Setblock(t, c, 6, 64, 5, "stone")
	servertest.Setblock(t, c, 7, 65, 5, "redstone_lamp")
	servertest.Setblock(t, c, 6, 65, 5, "redstone_wire[west=side,east=side]")
	servertest.Setblock(t, c, 5, 64, 5, "redstone_wire[east=up]")
	servertest.Setblock(t, c, 4, 64, 5, "redstone_block")
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 3, 67, 0, "minecraft:redstone_lamp", map[string]string{"lit": "true"})
	servertest.ExpectBlockNamed(t, srv, 6, 65, 5, "minecraft:redstone_wire", map[string]string{"power": "14"})
	servertest.ExpectBlockNamed(t, srv, 7, 65, 5, "minecraft:redstone_lamp", map[string]string{"lit": "true"})

	lampOff, _ := registry.FindState("minecraft:redstone_lamp", map[string]string{"lit": "false"})
	c.UseBlock(2, 64, 0)
	c.Settle()
	servertest.WaitForTicks(t, srv, 20, func() bool { return srv.BlockAt(3, 67, 0) == lampOff })

	servertest.ExpectBlockNamed(t, srv, 3, 65, 0, "minecraft:redstone_torch", map[string]string{"lit": "false"})
	servertest.ExpectBlockNamed(t, srv, 3, 67, 0, "minecraft:redstone_lamp", map[string]string{"lit": "false"})

	servertest.Setblock(t, c, 4, 64, 5, "air")
	c.PumpTicks(srv, 8, func(int32, []byte) bool { return false })

	servertest.ExpectBlockNamed(t, srv, 5, 64, 5, "minecraft:redstone_wire", map[string]string{"power": "0"})
	servertest.ExpectBlockNamed(t, srv, 6, 65, 5, "minecraft:redstone_wire", map[string]string{"power": "0"})
	servertest.ExpectBlockNamed(t, srv, 7, 65, 5, "minecraft:redstone_lamp", map[string]string{"lit": "false"})
}

func TestRepeaterPlacedBesideAPoweredDiodeArrivesLocked(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	srv.StopTick()

	servertest.Setblock(t, c, 5, 64, 5, "repeater[facing=south,powered=true]")

	locked, _ := registry.FindState("minecraft:repeater", map[string]string{"facing": "west", "locked": "true"})
	unlocked, _ := registry.FindState("minecraft:repeater", map[string]string{"facing": "west"})

	id, _ := registry.ItemID("minecraft:repeater")
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: id, Count: 1})
	c.MoveToGround(5.5, 64, 3.5, true)
	c.FacePlayer(5.5, 64, 3.5, 270, 0)
	c.Settle()
	c.PlaceBlock(5, 63, 4, protocol.FaceTop)
	servertest.AwaitBlockUpdate(t, c, 5, 64, 4, locked)
	servertest.ExpectBlockNamed(t, srv, 5, 64, 4, "minecraft:repeater", map[string]string{"facing": "west", "locked": "true"})

	c.Settle()

	servertest.Setblock(t, c, 5, 64, 5, "repeater[facing=south,powered=false]")
	servertest.AwaitBlockUpdate(t, c, 5, 64, 4, unlocked)
	servertest.ExpectBlockNamed(t, srv, 5, 64, 4, "minecraft:repeater", map[string]string{"facing": "west", "locked": "false"})
}

func pistonFacingDelta(facing string) (int32, int32, int32) {
	switch facing {
	case "down":
		return 0, -1, 0
	case "up":
		return 0, 1, 0
	case "north":
		return 0, 0, -1
	case "south":
		return 0, 0, 1
	case "west":
		return -1, 0, 0
	default:
		return 1, 0, 0
	}
}

func TestPistonIgnoresARedstoneBlockInFrontOnTheOtherFacings(t *testing.T) {
	t.Parallel()
	for i, facing := range []string{"up", "north", "south", "west", "east"} {
		t.Run(facing, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.AttachActor(t)

			dx, dy, dz := pistonFacingDelta(facing)
			for j, tc := range []struct{ name, piston string }{
				{"plain", "piston"},
				{"sticky", "sticky_piston"},
			} {
				bx, by, bz := int32(8+i), int32(70), int32(8+j*4)
				fx, fy, fz := bx+dx, by+dy, bz+dz
				servertest.Setblock(t, c, bx, by, bz, tc.piston+"[facing="+facing+"]")
				c.Settle()
				servertest.ExpectBlockNamed(t, srv, bx, by, bz, "minecraft:"+tc.piston, map[string]string{"extended": "false"})

				servertest.Setblock(t, c, fx, fy, fz, "redstone_block")
				c.Settle()
				c.PumpTicks(srv, 40, func(int32, []byte) bool { return false })

				servertest.ExpectBlockNamed(t, srv, bx, by, bz, "minecraft:"+tc.piston, map[string]string{"extended": "false", "facing": facing})
				servertest.ExpectBlockNamed(t, srv, fx, fy, fz, "minecraft:redstone_block", nil)
			}
		})
	}
}

func TestPistonReadsQuasiConnectivityFromTwoAbove(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 5, 64, 5, "piston[facing=east]")
	servertest.Setblock(t, c, 5, 66, 5, "redstone_block")
	c.Settle()

	servertest.ExpectBlockNamed(t, srv, 5, 64, 5, "minecraft:piston", map[string]string{"extended": "false"})

	servertest.Setblock(t, c, 4, 64, 5, "stone")
	c.PumpTicks(srv, 8, func(int32, []byte) bool { return false })

	servertest.ExpectBlockNamed(t, srv, 5, 64, 5, "minecraft:piston", map[string]string{"extended": "true"})
}
