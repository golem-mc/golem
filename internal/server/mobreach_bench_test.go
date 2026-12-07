package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
)

func BenchmarkReadMobReach(b *testing.B) {
	benchmarkReadMobReach(b, false)
}

func BenchmarkReadMobReachWithBoat(b *testing.B) {
	benchmarkReadMobReach(b, true)
}

func benchmarkReadMobReach(b *testing.B, withBoat bool) {
	s, w := newTrackerBenchServer(b)
	dim := s.allDims()[0]
	addBlockBenchPlayers(b, s, w, 1, -3, 3)
	y := float64(world.GroundLevel)
	for i := range 2000 {
		s.spawnMobInDim(dim, entity.TypeCow, float64(i%50)*4+0.5, y, float64(i/50)*4+0.5, int64(i+1), nil)
	}
	if withBoat {
		s.spawnBoat(w, "oak_boat", 0.5, y, 0.5, 0, customName{})
	}
	s.readMobReach()

	b.ReportAllocs()
	for b.Loop() {
		s.readMobReach()
	}
}

func BenchmarkReadMobReachDormantCarts(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	dim := s.allDims()[0]
	addBlockBenchPlayers(b, s, w, 1, -3, 3)
	far := func(i int) (float64, float64) {
		return float64(320 + (i*37)%320), float64(320 + (i*91)%320)
	}
	y := float64(world.GroundLevel)
	for i := range 300 {
		x, z := far(i)
		s.spawnMinecart(w, entity.MinecartChest, x, y, z)
	}
	for i := range 2200 {
		x, z := far(i)
		if i >= 2000 {
			x, z = float64(i%14)-7, float64(i/14%14)-7
		}
		s.spawnMobInDim(dim, entity.TypeCow, x, y, z, int64(i+1), nil)
	}
	s.readMobReach()

	b.ReportAllocs()
	for b.Loop() {
		s.readMobReach()
	}
}
