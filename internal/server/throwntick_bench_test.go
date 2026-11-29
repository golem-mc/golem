package server

import (
	"fmt"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
)

// BenchmarkTickThrownInHerd ticks thrown bodies above a flat world's herd,
// one more snowball every 20 ticks.
func BenchmarkTickThrownInHerd(b *testing.B) {
	for _, cows := range []int{0, 2000} {
		b.Run(strconv.Itoa(cows), func(b *testing.B) {
			cfg := config.Default()
			cfg.OnlineMode = false
			cfg.LevelName = b.TempDir()
			cfg.LevelType = TestFlatLevelType
			s, err := newServer(cfg, 1)
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(s.Shutdown)
			dim := s.allDims()[0]
			w := dim.w
			for x := int32(-4); x < 4; x++ {
				for z := int32(-4); z < 4; z++ {
					b.Cleanup(w.HoldEntityTicking(world.ChunkPos{X: x, Z: z}))
				}
			}
			w.FlushLighting()
			for i := range cows {
				x, z := float64(i%50)*2-49.5, float64(i/50)*2-39.5
				s.spawnMobInDim(dim, entity.TypeCow, x, world.GroundLevel, z, int64(i+1), nil)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := range b.N {
				if i%20 == 0 {
					b.StopTimer()
					s.ThrowThrown(entity.ThrownSnowball, 30, world.GroundLevel+3, 30, 0, -80, 0, int64(i))
					b.StartTimer()
				}
				s.tickThrowables()
			}
		})
	}
}

// BenchmarkTickThrowablesIdleCarts runs the thrown tick over idle minecarts
// with no thrown body anywhere.
func BenchmarkTickThrowablesIdleCarts(b *testing.B) {
	s, _ := newTrackerBenchServer(b)
	for i := range 2000 {
		x, z := float64(i%45)*2-45, float64(i/45)*2-45
		s.RunRconLine(fmt.Sprintf("summon minecart %v 64 %v", x, z))
	}
	for range 40 {
		s.tickThrowables()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickThrowables()
	}
}

// BenchmarkTickThrownBesideHulls runs the thrown tick over one snowball
// hanging beside idle minecarts and boats far from it.
func BenchmarkTickThrownBesideHulls(b *testing.B) {
	for _, hulls := range []int{0, 2000} {
		b.Run(strconv.Itoa(hulls), func(b *testing.B) {
			s, w := newTrackerBenchServer(b)
			for i := range hulls {
				x, z := float64(i%45)*2-45, float64(i/45)*2-45
				kind := "minecart"
				if i%2 == 1 {
					kind = "oak_boat"
				}
				s.RunRconLine(fmt.Sprintf("summon %s %v 64 %v", kind, x, z))
			}
			item, _ := registry.ItemID("minecraft:snowball")
			s.standThrown(entity.ThrownSnowball, w, 200.5, world.GroundLevel+10, 200.5, 0, 0, 0, 0, 0, 0, uuid.Nil,
				1, entity.NewRolls(1), protocol.ItemStack{ItemID: item, Count: 1})
			for _, it := range s.thrown {
				it.throwable.NoGravity = true
			}
			for range 40 {
				s.tickThrowables()
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				s.tickThrowables()
			}
		})
	}
}
