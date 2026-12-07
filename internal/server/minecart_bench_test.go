package server

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
)

func BenchmarkTickMinecartsInHerd(b *testing.B) {
	for _, moving := range []bool{false, true} {
		for _, cows := range []int{0, 2000} {
			name := fmt.Sprintf("parked/%d", cows)
			if moving {
				name = fmt.Sprintf("moving/%d", cows)
			}
			b.Run(name, func(b *testing.B) {
				s, w := newTrackerBenchServer(b)
				dim := s.allDims()[0]
				for i := range cows {
					s.spawnMobInDim(dim, entity.TypeCow, float64(i%45)-22, float64(world.GroundLevel), float64(i/45)-22, int64(i+1), nil)
				}
				cart := s.spawnMinecart(w, entity.MinecartPlain, 40, float64(world.GroundLevel), 40)
				step := func() {
					if moving {
						cart.cart.X, cart.cart.Z, cart.cart.VX = 40, 40, 0.3
					}
					s.tickMinecarts()
				}
				for range 20 {
					step()
				}
				b.ReportAllocs()
				b.ResetTimer()
				for range b.N {
					step()
				}
			})
		}
	}
}

func BenchmarkTickMinecartsDormantCarts(b *testing.B) {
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
	for range 5 {
		s.tickMinecarts()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickMinecarts()
	}
}
