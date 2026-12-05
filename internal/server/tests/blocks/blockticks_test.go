package blocks

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func TestADirtPathUnderASolidBlockTurnsToDirt(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Camper", servertest.OpsListing(t, "Camper"))

	srv.StopTick()

	servertest.SetFarmBlock(t, c, srv, 5, 63, 0, "minecraft:dirt_path", nil)
	servertest.SetFarmBlock(t, c, srv, 5, 64, 0, "minecraft:stone", nil)

	srv.TickPhysics(1)

	dirt := servertest.CropsStateOf(t, "minecraft:dirt", nil)
	servertest.AwaitBlockUpdate(t, c, 5, 63, 0, dirt)
	if got := srv.BlockAt(5, 63, 0); got != dirt {
		t.Errorf("the path under the stone = %d, want %d (dirt)", got, dirt)
	}
}

func TestFrostedIceMeltsUnderTheSky(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Camper", servertest.OpsListing(t, "Camper"))

	srv.StopTick()
	servertest.SeedPhysics(t, srv, servertest.CropsSeed)

	servertest.SetFarmBlock(t, c, srv, 5, 64, 0, "minecraft:frosted_ice", map[string]string{"age": "3"})

	srv.TickPhysics(150)

	water := servertest.CropsStateOf(t, "minecraft:water", map[string]string{"level": "0"})
	servertest.AwaitBlockUpdate(t, c, 5, 64, 0, water)
	if got := srv.BlockAt(5, 64, 0); got != water {
		t.Errorf("the frosted ice in the sky = %d, want %d (water)", got, water)
	}
}

func TestReplacementBlockTick(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Camper", servertest.OpsListing(t, "Camper"))
	srv.StopTick()

	const y, z = -60, 3
	full := map[string]string{"level": "7"}
	servertest.SetFarmBlock(t, c, srv, 6, y, z, "minecraft:frosted_ice", nil)
	waiting := servertest.SetFarmBlock(t, c, srv, 6, y, z, "minecraft:composter", full)
	servertest.SetFarmBlock(t, c, srv, 8, y, z, "minecraft:composter", full)
	observer := servertest.SetFarmBlock(t, c, srv, 8, y, z, "minecraft:observer", map[string]string{"facing": "north", "powered": "false"})

	for tick := 1; tick <= 19; tick++ {
		srv.TickPhysics(1)
		if got := srv.BlockAt(6, y, z); got != waiting {
			t.Fatalf("tick %d: composter state = %d, want %d (level 7)", tick, got, waiting)
		}
	}
	if got := srv.BlockAt(8, y, z); got != observer {
		t.Fatalf("tick 19: observer state = %d, want %d (unpowered)", got, observer)
	}
	srv.TickPhysics(1)
	ready := servertest.CropsStateOf(t, "minecraft:composter", map[string]string{"level": "8"})
	if got := srv.BlockAt(6, y, z); got != ready {
		t.Errorf("tick 20: composter state = %d, want %d (level 8)", got, ready)
	} else {
		servertest.AwaitBlockUpdate(t, c, 6, y, z, ready)
	}
	if got := srv.BlockAt(8, y, z); got != observer {
		t.Errorf("tick 20: observer state = %d, want %d (unpowered)", got, observer)
	}
}

func TestAnUnsupportedChorusFlowerBreaks(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Camper", servertest.OpsListing(t, "Camper"))

	srv.StopTick()

	servertest.SetFarmBlock(t, c, srv, 5, 64, 0, "minecraft:chorus_flower", map[string]string{"age": "0"})
	srv.TickPhysics(1)

	drops := servertest.AwaitCropBreak(t, c, 5, 64, 0, 0)
	if got := srv.BlockAt(5, 64, 0); got != 0 {
		t.Errorf("the unsupported chorus flower = %d, want 0 (air)", got)
	}
	for _, drop := range drops {
		if name, _ := registry.ItemName(drop.ItemID); name != "minecraft:chorus_flower" {
			t.Errorf("the unsupported chorus flower dropped %s, want only chorus_flower or nothing", name)
		}
	}
}

func TestAnItemOnAPathIsPushedUpAsItTurnsToDirt(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Camper", servertest.OpsListing(t, "Camper"))

	srv.StopTick()

	servertest.SetFarmBlock(t, c, srv, 5, 63, 0, "minecraft:dirt_path", nil)
	srv.SpawnItemEntity(5.5, 63+15.0/16.0+entity.ItemHalfSize, 0.5, "minecraft:stick", 1)
	servertest.SetFarmBlock(t, c, srv, 5, 64, 0, "minecraft:stone", nil)
	srv.TickPhysics(1)

	items := srv.ItemsInDimension(world.DimensionName)
	if len(items) != 1 {
		t.Fatalf("item entities in the world = %d, want 1", len(items))
	}
	if got := items[0].Y - entity.ItemHalfSize; servertest.Abs64(got-64.0) > 0.001 {
		t.Errorf("the item on the path that turned to dirt = feet y %v, want 64", got)
	}
}
