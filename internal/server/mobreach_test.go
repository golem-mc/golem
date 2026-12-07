package server

import (
	"github.com/google/uuid"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
)

func TestChunkReachPreservesInsertionOrder(t *testing.T) {
	type box struct{ minX, minZ, maxX, maxZ float64 }
	boxes := []box{
		{1, 1, 2, 2},
		{4, 5, 6, 7}, // same padded rectangle
		{1, 1, 16.5, 2},
		{-0.5, 1, 16.5, 2},
		{-0.5, -0.5, 16.5, 2},
		{-0.5, -0.5, 16.5, 16.5},
		{1, 1, 2, 2},              // nonconsecutive repeat
		{-16.5, -0.5, -15.5, 0.5}, // crosses both x = -16 and z = 0
		{-17.5, -1.5, -14.5, 1.5}, // same rectangle across both boundaries
	}
	var reach chunkReach
	for pass, batch := range [][]box{boxes, boxes[len(boxes)-1:]} {
		reach.reset()
		seen := make(map[world.ChunkPos]bool)
		var want []world.ChunkPos
		for _, b := range batch {
			for x := world.ChunkOf(b.minX) - 1; x <= world.ChunkOf(b.maxX)+1; x++ {
				for z := world.ChunkOf(b.minZ) - 1; z <= world.ChunkOf(b.maxZ)+1; z++ {
					pos := world.ChunkPos{X: x, Z: z}
					if !seen[pos] {
						seen[pos] = true
						want = append(want, pos)
					}
				}
			}
			reach.addBox(b.minX, 0, b.minZ, b.maxX, 1, b.maxZ)
			if !slices.Equal(reach.list, want) {
				t.Fatalf("pass %d after adding %+v: chunks = %v, want %v", pass+1, b, reach.list, want)
			}
		}
	}
}

func TestCrammingMobReachSkipsWithoutVehicles(t *testing.T) {
	w := new(world.World)
	mob := entity.NewMob(entity.TypeCow, 1, 0.5, 64, 0.5, 1)
	dim := &dimension{w: w, mobs: &mobHerd{herd: entity.Mobs{mob}}}
	dim.mobs.chunks.Add(mob, &mob.Filing, entity.ChunkAt(mob.X, mob.Z), uuid.UUID{1})
	s := new(Server)
	dims := []*dimension{dim}
	s.dimsList.Store(&dims)
	in := new(mobTickInputs)

	s.readMobReach()
	if got := len(dim.reach.list); got != 0 {
		t.Fatalf("without vehicles, filed %d chunks of mob reach", got)
	}

	boat := &boatEntity{w: w, boat: entity.NewBoat(2, 0.5, 64, 0.5, 0)}
	s.boats = []*boatEntity{boat}
	s.boatChunks.Add(boat, &boat.boat.Filing, entity.ChunkAt(0.5, 0.5), uuid.UUID{2})
	s.readMobReach()
	if got := len(s.nearHullsByWorld()[w]); got != 1 {
		t.Fatalf("with a boat in mob reach, got %d hulls, want 1", got)
	}
	s.readMobVehicleCrowds(in)
	if got := len(dim.vehicles.Bodies); got != 1 {
		t.Fatalf("with a boat in mob reach, got %d cramming bodies, want 1", got)
	}

	s.boats = nil
	s.readMobReach()
	cart := &minecartEntity{w: w, cart: entity.NewMinecart(3, 0.5, 64, 0.5)}
	s.minecarts = []*minecartEntity{cart}
	s.minecartChunks.Add(cart, &cart.cart.Filing, entity.ChunkAt(0.5, 0.5), uuid.UUID{3})
	if got := len(s.nearHullsByWorld()[w]); got != 0 {
		t.Fatalf("after removing the last boat, got %d hulls", got)
	}
	s.readMobVehicleCrowds(in)
	if got := len(dim.vehicles.Bodies); got != 0 {
		t.Fatalf("after skipping reach, got %d cramming bodies", got)
	}

	s.readMobReach()
	s.readMobVehicleCrowds(in)
	if got := len(dim.vehicles.Bodies); got != 1 {
		t.Fatalf("with a minecart in mob reach, got %d cramming bodies, want 1", got)
	}
}

func TestMobReachFollowsVehiclesInTheirDimension(t *testing.T) {
	over, nether := new(world.World), new(world.World)
	herd := &mobHerd{}
	cow := entity.NewMob(entity.TypeCow, 1, 0.5, 64, 0.5, 1)
	herd.chunks.Add(cow, &cow.Filing, entity.ChunkAt(cow.X, cow.Z), uuid.UUID{1})
	dims := []*dimension{{w: over, mobs: herd}, {w: nether, mobs: &mobHerd{}}}
	s := new(Server)
	s.dimsList.Store(&dims)
	s.boats = []*boatEntity{
		{w: over, boat: entity.NewBoat(2, 16.5, 64, 0.5, 0)},
		{w: over, boat: entity.NewBoat(3, 5*16+0.5, 64, 0.5, 0)},
		{w: nether, boat: entity.NewBoat(4, 0.5, 64, 0.5, 0)},
	}
	for i, b := range s.boats {
		s.boatChunks.Add(b, &b.boat.Filing, entity.ChunkAt(b.boat.X, b.boat.Z), uuid.UUID{byte(i + 2)})
	}
	s.readMobReach()
	for _, c := range []struct {
		dim  int
		pos  world.ChunkPos
		want bool
	}{{0, world.ChunkPos{X: 1}, true}, {0, world.ChunkPos{X: 5}, false}, {1, world.ChunkPos{}, false}} {
		if _, got := dims[c.dim].reach.set[c.pos]; got != c.want {
			t.Errorf("dimension %d reach has %v = %t, want %t", c.dim, c.pos, got, c.want)
		}
	}
}
