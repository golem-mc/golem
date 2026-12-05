package server

import (
	"io"
	"log/slog"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func BenchmarkTickMobsVillagerHall(b *testing.B) {
	oldLog := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	b.Cleanup(func() { slog.SetDefault(oldLog) })
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = b.TempDir()
	cfg.LevelType = TestFlatLevelType
	s, err := newServer(cfg, 1)
	if err != nil {
		b.Fatal(err)
	}
	dim := s.allDims()[0]
	var holds []world.ChunkPos
	for cx := int32(-2); cx < 2; cx++ {
		for cz := int32(-2); cz < 2; cz++ {
			holds = append(holds, world.ChunkPos{X: cx, Z: cz})
		}
	}
	for _, pos := range holds {
		dim.w.SetChunkForced(pos, true)
	}
	b.Cleanup(func() {
		for _, pos := range holds {
			dim.w.SetChunkForced(pos, false)
		}
		s.Shutdown()
	})
	dim.w.FlushLighting()
	s.SetDayTime(6000)

	bed, _ := registry.BlockByName("minecraft:red_bed")
	lectern, _ := registry.BlockByName("minecraft:lectern")
	for i := range 100 {
		s.SetBlock(int32(-20+i%10*2), 64, int32(-20+i/10*2), bed.DefaultState())
		s.SetBlock(int32(i%10*2), 64, int32(-20+i/10*2), lectern.DefaultState())
	}
	for i := range 200 {
		s.spawnMobInDim(dim, entity.TypeVillager, float64(-20+i%20*2)+0.5, 64, float64(-20+i/20*4)+0.5, int64(i+1), nil)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for range 200 {
			dim.w.TickTime()
			s.raidState.tick++
			s.tickMobs()
		}
	}
}
