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
	s, w := newTrackerBenchServer(t)
	addBlockBenchPlayers(t, s, w, 1, -3, 3)
	dim := s.allDims()[0]
	y := float64(world.GroundLevel)
	s.spawnMobInDim(dim, entity.TypeCow, 0.5, y, 0.5, 1, nil)
	in := new(mobTickInputs)

	s.readMobReach()
	if got := len(dim.reach.list); got != 0 {
		t.Fatalf("without vehicles, filed %d chunks of mob reach", got)
	}

	boat := s.spawnBoat(w, "oak_boat", 0.5, y, 0.5, 0, customName{})
	s.readMobReach()
	if got := len(s.nearHullsByWorld()[w]); got != 1 {
		t.Fatalf("with a boat in mob reach, got %d hulls, want 1", got)
	}
	s.readMobVehicleCrowds(in)
	if got := len(dim.vehicles.Bodies); got != 1 {
		t.Fatalf("with a boat in mob reach, got %d cramming bodies, want 1", got)
	}

	s.killBoat(boat)
	s.boats, s.boatChunks = nil, entity.ChunkIndex[*boatEntity]{}
	s.readMobReach()
	s.spawnMinecart(w, entity.MinecartPlain, 0.5, y, 0.5)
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
	s, w := newTrackerBenchServer(t)
	addBlockBenchPlayers(t, s, w, 1, -3, 3)
	dims := s.allDims()
	y := float64(world.GroundLevel)
	s.spawnMobInDim(dims[0], entity.TypeCow, 0.5, y, 0.5, 1, nil)
	s.spawnBoat(w, "oak_boat", 16.5, y, 0.5, 0, customName{})
	s.spawnBoat(w, "oak_boat", 5*16+0.5, y, 0.5, 0, customName{})
	// The easternmost player centre is chunk 1.
	edge := 1 + s.simulationDistance.Load() + 2
	for _, x := range []int32{edge, edge + 1} {
		s.spawnMobInDim(dims[0], entity.TypeCow, float64(x*16)+0.5, y, 0.5, 1, nil)
		s.spawnBoat(w, "oak_boat", float64(x*16)+0.5, y, 0.5, 0, customName{})
	}
	s.readMobReach()
	for _, c := range []struct {
		pos  world.ChunkPos
		want bool
	}{{world.ChunkPos{X: 1}, true}, {world.ChunkPos{X: 5}, false},
		{world.ChunkPos{X: edge}, true}, {world.ChunkPos{X: edge + 1}, false}} {
		if _, got := dims[0].reach.set[c.pos]; got != c.want {
			t.Errorf("reach has %v = %t, want %t", c.pos, got, c.want)
		}
	}
}
