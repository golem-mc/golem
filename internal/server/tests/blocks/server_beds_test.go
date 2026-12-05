package blocks

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func doorStateName(facing, half, open string) uint16 {
	id, ok := registry.FindState("minecraft:oak_door", map[string]string{
		"facing": facing,
		"half":   half,
		"open":   open,
	})
	if !ok {
		panic("no such door state")
	}
	return id
}

func TestBedPlacementFacesTheLookDirectionAndStandsItsHead(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Actor")

	c.SetCreativeSlot(player.HotbarSlot, servertest.ItemStack(t, "minecraft:red_bed", 1))

	c.FacePlayer(0.5, 64, 0.5, 0, 0)
	c.PlaceBlock(5, 63, 0, protocol.FaceTop)
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 5, 64, 0, "minecraft:red_bed", map[string]string{
		"part": "foot", "facing": "south", "occupied": "false",
	})
	servertest.ExpectBlockNamed(t, srv, 5, 64, 1, "minecraft:red_bed", map[string]string{
		"part": "head", "facing": "south", "occupied": "false",
	})

	c.FacePlayer(0.5, 64, 0.5, 90, 0)
	c.PlaceBlock(0, 63, 5, protocol.FaceTop)
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 0, 64, 5, "minecraft:red_bed", map[string]string{
		"part": "foot", "facing": "west", "occupied": "false",
	})
	servertest.ExpectBlockNamed(t, srv, -1, 64, 5, "minecraft:red_bed", map[string]string{
		"part": "head", "facing": "west", "occupied": "false",
	})
}

func TestBedPlacementIsRefusedWhenTheHeadCellIsTaken(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Actor")

	stone, ok := registry.FindState("minecraft:stone", nil)
	if !ok {
		t.Fatal("no stone state")
	}
	if !srv.SetBlock(5, 64, 1, stone) {
		t.Fatal("could not place the blocking stone")
	}

	c.SetCreativeSlot(player.HotbarSlot, servertest.ItemStack(t, "minecraft:red_bed", 1))
	c.FacePlayer(0.5, 64, 0.5, 0, 0)
	c.PlaceBlock(5, 63, 0, protocol.FaceTop)
	c.Settle()

	if state := srv.BlockAt(5, 64, 0); state != 0 {
		name, _ := servertest.StateProps(state)
		t.Fatalf("bed foot was placed over a taken head cell: (%d,%d,%d) holds %q", 5, 64, 0, name)
	}
}

func TestSurvivalBreakingBedFootLeavesExactlyOneItem(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalConfig(), "Actor")

	if !srv.SetBlock(5, 64, 0, servertest.BedStateName("red", "foot", "south")) ||
		!srv.SetBlock(5, 64, 1, servertest.BedStateName("red", "head", "south")) {
		t.Fatal("could not stand the bed")
	}

	c.MoveToGround(0.5, 64, 0.5, true)
	servertest.HoldTicks(t, srv)
	c.BreakBlock(5, 64, 0)
	c.Settle()
	servertest.UntilTicks(t, srv, 20, "the bed head popped", func() bool { return srv.BlockAt(5, 64, 1) == 0 })

	if state := srv.BlockAt(5, 64, 1); state != 0 {
		name, _ := servertest.StateProps(state)
		t.Fatalf("the bed head is still standing after its foot broke: %q", name)
	}
	servertest.ExpectOneDroppedItem(t, srv, "minecraft:red_bed")
}

func TestDoorBreaksWhenItsSupportGoes(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Actor")

	if !srv.SetBlock(5, 64, 0, doorStateName("south", "lower", "false")) ||
		!srv.SetBlock(5, 65, 0, doorStateName("south", "upper", "false")) {
		t.Fatal("could not stand the door")
	}

	c.BreakBlock(5, 63, 0)
	c.Settle()

	if state := srv.BlockAt(5, 64, 0); state != 0 {
		name, _ := servertest.StateProps(state)
		t.Fatalf("the door's lower half is still standing with nothing under it: %q", name)
	}
	if state := srv.BlockAt(5, 65, 0); state != 0 {
		name, _ := servertest.StateProps(state)
		t.Fatalf("the door's upper half is still standing with nothing under it: %q", name)
	}
	servertest.ExpectOneDroppedItem(t, srv, "minecraft:oak_door")
}

func TestDoorHandToggleOpensBothHalves(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Actor")

	if !srv.SetBlock(5, 64, 0, doorStateName("south", "lower", "false")) ||
		!srv.SetBlock(5, 65, 0, doorStateName("south", "upper", "false")) {
		t.Fatal("could not stand the door")
	}

	c.UseBlock(5, 64, 0)
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 5, 64, 0, "minecraft:oak_door", map[string]string{"open": "true"})
	servertest.ExpectBlockNamed(t, srv, 5, 65, 0, "minecraft:oak_door", map[string]string{"open": "true"})

	c.UseBlock(5, 64, 0)
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 5, 64, 0, "minecraft:oak_door", map[string]string{"open": "false"})
	servertest.ExpectBlockNamed(t, srv, 5, 65, 0, "minecraft:oak_door", map[string]string{"open": "false"})
}

func TestBedUseByDaySetsTheRespawnPointAndSaysSo(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Actor")

	if !srv.SetBlock(5, 64, 0, servertest.BedStateName("red", "foot", "south")) ||
		!srv.SetBlock(5, 64, 1, servertest.BedStateName("red", "head", "south")) {
		t.Fatal("could not stand the bed")
	}
	c.StandAt(2.5, 64, 0.5, 0)
	srv.SetDayTime(6000)

	c.UseBlock(5, 64, 0)
	c.ExpectSystemChat("block.minecraft.set_spawn", false)
	c.ExpectSystemChat("block.minecraft.bed.no_sleep", true)

	spawn, _, ok := srv.SpawnPointOf("Actor")
	if !ok {
		t.Fatal("the bed did not set a spawn point")
	}
	if spawn.X != 5 || spawn.Y != 64 || spawn.Z != 1 {
		t.Errorf("spawn point is (%d,%d,%d), want the bed's head (5,64,1)", spawn.X, spawn.Y, spawn.Z)
	}
}

func TestBedUseInTheNetherExplodes(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Actor")

	srv.MovePlayerToDimension("Actor", world.NetherName, 85, 40, 85)
	if !c.Pump(servertest.JoinTimeout, nil, func(int32, []byte) bool {
		return srv.PlayerDimension("Actor") == world.NetherName &&
			srv.ChunkLoadedInDimension(world.NetherName, 88, 88)
	}) {
		t.Fatal("the nether never arrived for the actor")
	}

	if !srv.SetBlockInDimension(world.NetherName, 88, 40, 88, servertest.BedStateName("red", "foot", "south")) ||
		!srv.SetBlockInDimension(world.NetherName, 88, 40, 89, servertest.BedStateName("red", "head", "south")) {
		t.Fatal("could not stand the bed in the nether")
	}

	c.UseBlock(88, 40, 88)
	c.Settle()

	for _, pos := range [][3]int32{{88, 40, 88}, {88, 40, 89}, {87, 40, 89}} {
		if state := srv.BlockInDimension(world.NetherName, pos[0], pos[1], pos[2]); state != 0 {
			name, _ := servertest.StateProps(state)
			t.Errorf("nether block at (%d,%d,%d) survived the bed: %q", pos[0], pos[1], pos[2], name)
		}
	}
}

func netherFires(t *testing.T, srv *server.Server, x0, x1, y, z0, z1 int32) int {
	t.Helper()
	fire, ok := registry.FindState("minecraft:fire", nil)
	if !ok {
		t.Fatal("the block registry has no minecraft:fire")
	}
	fireName, _ := servertest.StateProps(fire)
	n := 0
	for x := x0; x <= x1; x++ {
		for z := z0; z <= z1; z++ {
			name, _ := servertest.StateProps(srv.BlockInDimension(world.NetherName, x, y, z))
			if name != fireName {
				continue
			}
			n++
			if below := srv.BlockInDimension(world.NetherName, x, y-1, z); below == 0 {
				t.Errorf("fire at (%d,%d,%d) stands over air", x, y, z)
			}
		}
	}
	return n
}

func netherRoom(t *testing.T, srv *server.Server, x0, x1, z0, z1 int32) {
	t.Helper()
	netherrack, ok := registry.FindState("minecraft:netherrack", nil)
	if !ok {
		t.Fatal("the block registry has no minecraft:netherrack")
	}
	for x := x0; x <= x1; x++ {
		for z := z0; z <= z1; z++ {
			srv.SetBlockInDimension(world.NetherName, x, 39, z, netherrack)
			for y := int32(40); y <= 46; y++ {
				srv.SetBlockInDimension(world.NetherName, x, y, z, 0)
			}
		}
	}
}
