package server

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/raid"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func BenchmarkTickRaids(b *testing.B) {
	b.Run("settled", func(b *testing.B) { benchTickRaids(b, true, false) })
	b.Run("countdown", func(b *testing.B) { benchTickRaids(b, false, true) })
	b.Run("search", func(b *testing.B) { benchTickRaids(b, false, false) })
	b.Run("activeMixedHerd", benchActiveRaidHerd)
}

func benchActiveRaidHerd(b *testing.B) {
	s, _ := newBlockBenchServer(b, 3)
	dim := s.allDims()[0]
	r := dim.raids.CreateOrExtend(raid.Player{UUID: uuid.New(), Alive: true}, 0, raid.Pos{Y: world.GroundLevel}, nil)
	for i := range 4000 {
		kind := entity.TypeCow
		switch i % 100 {
		case 0:
			kind = entity.TypePillager
		case 1:
			kind = entity.TypeVillager
		}
		s.spawnMobInDim(dim, kind, float64(i%64)+0.5, world.GroundLevel, float64(i/64)+0.5, int64(i+1), nil)
	}
	s.joinRaiders()
	if !r.Active() || r.Alive() != 40 {
		b.Fatalf("raid active %t with %d raiders, want an active raid with 40", r.Active(), r.Alive())
	}
	b.Run("joinRaiders", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s.joinRaiders()
		}
	})
	b.Run("tickRaiderViews", func(b *testing.B) {
		b.ReportAllocs()
		var tick int64
		for b.Loop() {
			tick++
			s.tickRaiderViews(tick)
		}
	})
}

func benchTickRaids(b *testing.B, raiders, forced bool) {
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = b.TempDir()
	cfg.LevelType = TestFlatLevelType
	s, err := newServer(cfg, 1)
	if err != nil {
		b.Fatal(err)
	}
	dim := s.allDims()[0]
	w := dim.w
	var holds []world.ChunkPos
	for cx := int32(-4); cx < 4; cx++ {
		for cz := int32(-4); cz < 4; cz++ {
			holds = append(holds, world.ChunkPos{X: cx, Z: cz})
		}
	}
	for _, pos := range holds {
		w.Acquire(pos)
	}
	if forced {
		for _, pos := range holds {
			w.SetChunkForced(pos, true)
		}
	}
	b.Cleanup(func() {
		for _, pos := range holds {
			w.Release(pos)
		}
		s.Shutdown()
	})
	w.FlushLighting()

	y := int32(world.GroundLevel)
	w.SetBlock(0, y, 0, registry.MustState("minecraft:bell", nil))
	for i := range int32(6) {
		w.SetBlock(-10+4*i, y, 6, registry.MustState("minecraft:red_bed", map[string]string{"part": "head"}))
	}
	s.SetBlock(2, y, 0, registry.MustState("minecraft:lectern", nil))
	s.SpawnVillagerAtJobSite("minecraft:librarian", nil, 2.5, float64(y), 1.5, 2, y, 0)
	for range 400 {
		s.tickMobs()
		if dim.isVillage(0, int(y), 0) {
			break
		}
	}
	if !dim.isVillage(0, int(y), 0) {
		b.Fatal("the villager never claimed the bell")
	}
	at := raid.Pos{X: 0, Y: int(y), Z: 0}
	dim.raids.CreateOrExtend(raid.Player{UUID: uuid.New(), Alive: true}, 0, at, s.villagePOIsAround(dim, at, 64))
	for i := range 40 {
		if !raiders {
			break
		}
		s.spawnMobInDim(dim, entity.TypePillager, float64(i%10)*3-15, float64(y), float64(i/10)*3-6, int64(i), nil)
	}
	for range 40 {
		s.tickMobs()
		s.tickRaids()
	}
	restart := func() {
		s.raidsMu.Lock()
		for _, r := range dim.raids.All() {
			dim.raids.Discard(r)
		}
		s.raidsMu.Unlock()
		dim.raids.CreateOrExtend(raid.Player{UUID: uuid.New(), Alive: true}, 0, at, s.villagePOIsAround(dim, at, 64))
	}
	if !raiders {
		restart()
	}
	if len(dim.raids.All()) == 0 {
		b.Fatal("the raid ended during the settling ticks")
	}
	b.ReportAllocs()
	b.ResetTimer()
	var worst time.Duration
	for i := range b.N {
		if !raiders && i%250 == 249 {
			b.StopTimer()
			restart()
			b.StartTimer()
		}
		start := time.Now()
		s.tickRaids()
		worst = max(worst, time.Since(start))
	}
	b.ReportMetric(float64(worst.Microseconds()), "worst-us")
}
