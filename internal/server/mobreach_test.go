package server

import (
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
		// Overlapping rectangles that change one bound at a time.
		{1, 1, 16.5, 2},
		{-0.5, 1, 16.5, 2},
		{-0.5, -0.5, 16.5, 2},
		{-0.5, -0.5, 16.5, 16.5},
		{1, 1, 2, 2},              // nonconsecutive repeat
		{-16.5, -0.5, -15.5, 0.5}, // crosses both x = -16 and z = 0
		{-17.5, -1.5, -14.5, 1.5}, // same rectangle across both boundaries
	}
	var reach chunkReach
	// The first box after reset repeats the previous pass's last rectangle.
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
	s := new(Server)
	dims := []*dimension{dim}
	s.dimsList.Store(&dims)
	in := new(mobTickInputs)

	s.readMobReach()
	if got := len(dim.reach.list); got != 0 {
		t.Fatalf("without vehicles, filed %d chunks of mob reach", got)
	}

	s.boats = []*boatEntity{{w: w, boat: entity.NewBoat(2, 0.5, 64, 0.5, 0)}}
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
	// A vehicle arriving between the reach and vehicle reads must use the next tick's reach.
	s.minecarts = []*minecartEntity{{w: w, cart: entity.NewMinecart(3, 0.5, 64, 0.5)}}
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
