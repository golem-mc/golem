package server

import (
	"log/slog"
	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func newBlockBenchServer(b testing.TB, chunks int32) (*Server, *world.World) {
	logger := slog.Default()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	b.Cleanup(func() { slog.SetDefault(logger) })
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = b.TempDir()
	cfg.LevelType = TestFlatLevelType
	s, err := newServer(cfg, 1)
	if err != nil {
		b.Fatal(err)
	}
	s.SetSpawning(false)
	w := s.world
	var holds []world.ChunkPos
	for x := int32(-1); x <= chunks; x++ {
		for z := int32(-1); z <= chunks; z++ {
			pos := world.ChunkPos{X: x, Z: z}
			w.Acquire(pos)
			holds = append(holds, pos)
		}
	}
	b.Cleanup(func() {
		s.mu.Lock()
		clear(s.clients)
		s.mu.Unlock()
		for _, pos := range holds {
			w.Release(pos)
		}
		s.Shutdown()
	})
	return s, w
}

func holdBlockBenchChunks(b *testing.B, s *Server, w *world.World, chunks int32) {
	b.Helper()
	for x := range chunks {
		for z := range chunks {
			b.Cleanup(w.HoldEntityTicking(world.ChunkPos{X: x, Z: z}))
		}
	}

	ticks := s.newEntityGate().blockFilter(s.dimensionOfWorld(w))
	for x := range chunks {
		for z := range chunks {
			pos := world.ChunkPos{X: x, Z: z}
			if !ticks(pos) {
				b.Fatalf("fixture chunk %v is not eligible for block ticks", pos)
			}
		}
	}
}

func BenchmarkEmptyHopperField(b *testing.B) {
	s, w := newBlockBenchServer(b, 2)
	for x := range int32(2) {
		for z := range int32(2) {
			b.Cleanup(w.HoldEntityTicking(world.ChunkPos{X: x, Z: z}))
		}
	}
	hopper := registry.MustState("minecraft:hopper", map[string]string{"facing": "down", "enabled": "true"})
	for x := range int32(32) {
		for z := range int32(32) {
			w.SetBlock(x, 64, z, hopper)
			w.EnsureBlockEntity(x, 64, z, world.KindHopper)
		}
	}
	w.FlushLighting()
	for range 10 {
		w.TickTime()
		s.tickBlockEntities()
	}
	b.ReportAllocs()
	for b.Loop() {
		w.TickTime()
		s.tickBlockEntities()
	}
}

func BenchmarkIdleHoppers(b *testing.B) {
	const (
		side        = 128
		chunks      = side / 16
		warmupTicks = 10
	)
	cobble, _ := registry.ItemID("minecraft:cobblestone")
	y := int32(world.GroundLevel + 3)
	build := func(b *testing.B, facing string, fill func(be *world.BlockEntity), above uint16, aboveKind world.BlockEntityKind) (*Server, *world.World, []*world.BlockEntity) {
		s, w := newBlockBenchServer(b, chunks)
		state := registry.MustState("minecraft:hopper", map[string]string{"facing": facing, "enabled": "true"})
		var bes []*world.BlockEntity
		for x := range int32(side) {
			for z := range int32(side) {
				w.SetBlock(x, y, z, state)
				be := w.EnsureBlockEntity(x, y, z, world.KindHopper)
				if fill != nil {
					fill(be)
				}
				bes = append(bes, be)
				if above != 0 {
					w.SetBlock(x, y+1, z, above)
					if aboveKind != world.KindNone {
						w.EnsureBlockEntity(x, y+1, z, aboveKind)
					}
				}
			}
		}
		w.FlushLighting()
		return s, w, bes
	}
	run := func(b *testing.B, s *Server, afterWarmup func()) {
		w := s.world
		holdBlockBenchChunks(b, s, w, chunks)
		for range warmupTicks {
			w.TickTime()
			s.tickBlockEntities()
		}
		if afterWarmup != nil {
			afterWarmup()
		}
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			w.TickTime()
			s.tickBlockEntities()
		}
		b.StopTimer()
		b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/(side*side), "ns/hopper")
	}
	full := func(be *world.BlockEntity) {
		for i := range 5 {
			be.Put(i, protocol.ItemStack{ItemID: cobble, Count: 64})
		}
	}
	b.Run("empty", func(b *testing.B) {
		s, _, _ := build(b, "down", nil, 0, world.KindNone)
		run(b, s, nil)
	})
	b.Run("empty_200_chest_carts", func(b *testing.B) {
		s, w, _ := build(b, "down", nil, 0, world.KindNone)
		for i := range 200 {
			s.spawnMinecart(w, "minecraft:chest_minecart", float64(-20-i%10), float64(y), float64(-20-i/10))
		}
		run(b, s, nil)
	})
	b.Run("empty_200_chest_boats", func(b *testing.B) {
		s, w, _ := build(b, "down", nil, 0, world.KindNone)
		for i := range 200 {
			s.spawnBoat(w, "minecraft:oak_chest_boat", float64(-20-i%10), float64(y), float64(-20-i/10), 0, customName{})
		}
		run(b, s, nil)
	})
	b.Run("cooling", func(b *testing.B) {
		s, w, bes := build(b, "down", nil, 0, world.KindNone)
		for _, be := range bes {
			be.Cooldown = 1 << 30
		}
		type cooldownSample struct {
			hopper   *world.BlockEntity
			cooldown int32
		}
		samples := make([]cooldownSample, 0, chunks*chunks)
		for x := range int32(chunks) {
			for z := range int32(chunks) {
				be := w.BlockEntity(x*16, y, z*16)
				if be == nil {
					b.Fatalf("missing hopper in fixture chunk (%d, %d)", x, z)
				}
				samples = append(samples, cooldownSample{hopper: be, cooldown: be.Cooldown})
			}
		}
		run(b, s, func() {
			for _, sample := range samples {
				be := sample.hopper
				if got, want := be.Cooldown, sample.cooldown-warmupTicks; got != want {
					b.Fatalf("hopper at (%d, %d) has cooldown %d after warmup, want %d", be.X, be.Z, got, want)
				}
			}
			for _, be := range bes {
				if be.Sleeping() {
					b.Fatalf("cooling hopper at (%d, %d) slept after warmup", be.X, be.Z)
				}
			}
		})
	})
	b.Run("disabled", func(b *testing.B) {
		s, w, bes := build(b, "down", nil, 0, world.KindNone)
		off := registry.MustState("minecraft:hopper", map[string]string{"facing": "down", "enabled": "false"})
		for x := range int32(side) {
			for z := range int32(side) {
				w.SetBlock(x, y, z, off)
			}
		}
		run(b, s, func() {
			for _, be := range bes {
				if !be.Sleeping() {
					b.Fatalf("disabled hopper at (%d, %d) did not sleep after warmup", be.X, be.Z)
				}
			}
		})
	})
	b.Run("empty_1000items", func(b *testing.B) {
		s, w, _ := build(b, "down", nil, 0, world.KindNone)
		for i := range 1000 {
			s.spawnItem(w, protocol.ItemStack{ItemID: cobble, Count: 1}, float64(-10-i%8), float64(y), float64(-10-i/8%8), 0, 0, 0, 0)
		}
		run(b, s, nil)
	})
	b.Run("empty_under_stone", func(b *testing.B) {
		s, _, _ := build(b, "down", nil, registry.MustState("minecraft:stone", nil), world.KindNone)
		run(b, s, nil)
	})
	b.Run("empty_under_empty_chest", func(b *testing.B) {
		s, _, _ := build(b, "down", nil, registry.MustState("minecraft:barrel", nil), world.KindBarrel)
		run(b, s, nil)
	})
	b.Run("full_into_air", func(b *testing.B) {
		s, _, _ := build(b, "down", full, 0, world.KindNone)
		run(b, s, nil)
	})
	b.Run("full_into_full_hopper", func(b *testing.B) {
		s, _, _ := build(b, "east", full, 0, world.KindNone)
		run(b, s, nil)
	})
}

func BenchmarkVehicleColumnDispatch(b *testing.B) {
	for _, bc := range []struct {
		name          string
		spaced, above int
		hopper        bool
		powered       bool
		covered       bool
	}{
		{name: "no_hopper", spaced: 200},
		{name: "one_hopper", spaced: 200, hopper: true},
		{name: "powered_hopper", spaced: 200, hopper: true, powered: true},
		{name: "empty_index", hopper: true},
		{name: "overlapping_boats", spaced: 200, above: 8, hopper: true},
		{name: "covered_hopper", hopper: true, covered: true},
		{name: "covered_hopper_with_boats", spaced: 200, hopper: true, covered: true},
	} {
		b.Run(bc.name, func(b *testing.B) {
			s, w := newBlockBenchServer(b, 0)
			for i := range bc.spaced {
				s.spawnBoat(w, "minecraft:oak_chest_boat", float64((i%20)*4), 64, float64(10+(i/20)*4), 0, customName{})
			}
			for range bc.above {
				s.spawnBoat(w, "minecraft:oak_chest_boat", 0.5, 65, 0.5, 0, customName{})
			}
			var hopper *world.BlockEntity
			if bc.hopper {
				w.SetBlock(0, 64, 0, registry.MustState("minecraft:hopper", map[string]string{"facing": "down", "enabled": strconv.FormatBool(!bc.powered)}))
				hopper = w.EnsureBlockEntity(0, 64, 0, world.KindHopper)
				b.Cleanup(w.HoldEntityTicking(world.ChunkPos{}))
			}
			var chest *world.BlockEntity
			if bc.covered {
				w.SetBlock(0, 65, 0, registry.BlockChest.DefaultState())
				chest = w.EnsureBlockEntity(0, 65, 0, world.KindChest)
			}
			s.tickBlockEntities()
			if bc.powered && !hopper.Sleeping() {
				b.Fatal("powered hopper did not sleep after warmup")
			}
			if bc.covered && (hopper.Sleeping() || hopper.HopperTargets == nil || !hopper.HopperTargets.Pull.Failed || hopper.HopperTargets.Pull.Entities[0] != chest) {
				b.Fatal("covered hopper did not stay awake and cache a failed chest pull")
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				s.tickBlockEntities()
			}
		})
	}
}

func BenchmarkFewHoppersManyCarts(b *testing.B) {
	for _, carts := range []int{0, 500} {
		b.Run(strconv.Itoa(carts)+"_chest_carts", func(b *testing.B) {
			s, w := newBlockBenchServer(b, 2)
			y := int32(world.GroundLevel + 3)
			hopper := registry.MustState("minecraft:hopper", map[string]string{"facing": "down", "enabled": "true"})
			for x := range int32(4) {
				w.SetBlock(x, y, 0, hopper)
				w.EnsureBlockEntity(x, y, 0, world.KindHopper)
			}
			w.FlushLighting()
			holdBlockBenchChunks(b, s, w, 2)
			for i := range carts {
				s.spawnMinecart(w, "minecraft:chest_minecart", float64(200+i%20), float64(y), float64(200+i/20))
			}
			for range 10 {
				w.TickTime()
				s.tickBlockEntities()
			}
			b.ReportAllocs()
			for b.Loop() {
				w.TickTime()
				s.tickBlockEntities()
			}
		})
	}
}
