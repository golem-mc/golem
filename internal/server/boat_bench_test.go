package server

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
)

func BenchmarkTickBoatOnStretchedLeash(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	y := float64(world.GroundLevel)
	knot, _, _ := s.tieKnot(w, 0, world.GroundLevel, 0)
	it := s.spawnBoat(w, "minecraft:oak_boat", 7.5, y, 0.5, 0, customName{})
	it.tie(knot.id, leashRef{})
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		it.boat.SetPos(7.5, y, 0.5)
		it.boat.Yaw, it.boat.VX, it.boat.VY, it.boat.VZ = 0, 0, 0, 0
		for range 8 {
			s.tickBoats()
		}
	}
	b.StopTimer()
	if it.holder != knot.id || it.boat.X >= 7.5 {
		b.Fatal("the leash did not pull the boat")
	}
}

func BenchmarkTickBoatLeashedToHappyGhast(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	y := float64(world.GroundLevel)
	ghast := s.spawnMobInDim(s.allDims()[0], entity.TypeHappyGhast, 0.5, y+3, 0.5, 1, nil)
	s.SetMobNoAI(ghast)
	boat := s.spawnBoat(w, "minecraft:oak_boat", 4.5, y, 0.5, 0, customName{})
	boat.tie(ghast, leashRef{})
	b.ReportAllocs()
	for b.Loop() {
		s.tickBoats()
		s.tickMobs()
	}
	if boat.holder != ghast {
		b.Fatal("the boat lost its leash")
	}
}

func BenchmarkTickBoatsInHerd(b *testing.B) {
	for _, cows := range []int{0, 2000} {
		b.Run(fmt.Sprint(cows), func(b *testing.B) {
			s, w := newTrackerBenchServer(b)
			dim := s.allDims()[0]
			for i := range cows {
				s.spawnMobInDim(dim, entity.TypeCow, float64(i%45)-22, float64(world.GroundLevel), float64(i/45)-22, int64(i+1), nil)
			}
			s.spawnBoat(w, "minecraft:oak_boat", 40, float64(world.GroundLevel), 40, 0, customName{})
			for range 20 {
				s.tickBoats()
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				s.tickBoats()
			}
		})
	}
}
