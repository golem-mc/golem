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

func BenchmarkTickMobsVillagerHall(b *testing.B) { benchVillagerHall(b, 200, 2, 10, 2, 2) }

func BenchmarkTickMobsVillagerSpread(b *testing.B) { benchVillagerHall(b, 600, 5, 20, 8, 5) }

func benchVillagerHall(b *testing.B, villagers, spacing, sitesPerRow, siteStep, chunks int) {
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
	for cx := int32(-chunks); cx < int32(chunks); cx++ {
		for cz := int32(-chunks); cz < int32(chunks); cz++ {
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
	half := int32(sitesPerRow * siteStep / 2)
	for i := range sitesPerRow * sitesPerRow / 2 {
		x, z := int32(i%sitesPerRow*siteStep)-half, int32(i/sitesPerRow*siteStep)-half
		s.SetBlock(x, 64, z, bed.DefaultState())
		s.SetBlock(x+1, 64, z, lectern.DefaultState())
	}
	perRow := villagers / 20
	for i := range villagers {
		s.spawnMobInDim(dim, entity.TypeVillager, float64(i%perRow*spacing)-float64(perRow*spacing/2)+0.5, 64, float64(i/perRow*spacing)-float64(spacing*10)+0.5, int64(i+1), nil)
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
