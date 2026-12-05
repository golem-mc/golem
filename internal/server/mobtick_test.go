package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
)

func revisitServer(tb testing.TB) *Server {
	tb.Helper()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = tb.TempDir()
	cfg.LevelType = TestFlatLevelType
	s, err := newServer(cfg, 1)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(s.Shutdown)
	return s
}

func revisitSquare(s *Server, cycles int) {
	w := s.allDims()[0].w
	for range cycles {
		var held []world.ChunkPos
		for x := int32(100); x < 110; x++ {
			for z := int32(100); z < 110; z++ {
				pos := world.ChunkPos{X: x, Z: z}
				w.Acquire(pos)
				held = append(held, pos)
			}
		}
		s.tickMobs()
		for _, pos := range held {
			w.Release(pos)
		}
		w.FlushSaves()
		s.tickMobs()
	}
}

func TestRevisitedEmptyChunkLeavesWokenRecords(t *testing.T) {
	s := revisitServer(t)
	revisitSquare(s, 3)
	dim := s.allDims()[0]
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	if n := len(dim.mobs.woken); n != 0 {
		t.Errorf("len(woken) = %d, want 0", n)
	}
	for pos := range dim.mobs.listed {
		if pos.X >= 100 && pos.X < 110 && pos.Z >= 100 && pos.Z < 110 {
			t.Fatalf("chunk %v still listed", pos)
		}
	}
}

func BenchmarkLeaveUnloadedAfterRevisits(b *testing.B) {
	for _, stale := range []bool{false, true} {
		name := "Fresh"
		if stale {
			name = "Revisited"
		}
		b.Run(name, func(b *testing.B) {
			s := revisitServer(b)
			s.SetSpawning(false)
			if stale {
				h := s.allDims()[0].mobs
				s.mobsMu.Lock()
				for x := range int32(100) {
					for z := range int32(100) {
						h.woken[world.ChunkPos{X: 1000 + x, Z: z}] = struct{}{}
					}
				}
				s.mobsMu.Unlock()
			}
			w := s.allDims()[0].w
			var held []world.ChunkPos
			for x := range int32(4) {
				for z := range int32(4) {
					pos := world.ChunkPos{X: x, Z: z}
					w.Acquire(pos)
					held = append(held, pos)
				}
			}
			b.Cleanup(func() {
				for _, pos := range held {
					w.Release(pos)
				}
			})
			s.mobTickForce = true
			s.tickMobs()
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				s.mobTickForce = true
				s.tickMobs()
			}
		})
	}
}

func BenchmarkTickMobsFewChunkChanges(b *testing.B) {
	s := revisitServer(b)
	s.SetSpawning(false)
	w := s.allDims()[0].w
	var held []world.ChunkPos
	for x := range int32(50) {
		for z := range int32(40) {
			pos := world.ChunkPos{X: x, Z: z}
			w.Acquire(pos)
			held = append(held, pos)
		}
	}
	b.Cleanup(func() {
		for _, pos := range held {
			w.Release(pos)
		}
	})
	s.mobTickForce = true
	s.tickMobs()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		var churn []world.ChunkPos
		for z := range int32(4) {
			pos := world.ChunkPos{X: 1000, Z: z}
			w.Acquire(pos)
			churn = append(churn, pos)
		}
		s.mobTickForce = true
		s.tickMobs()
		for _, pos := range churn {
			w.Release(pos)
		}
		w.FlushSaves()
		s.mobTickForce = true
		s.tickMobs()
	}
}

func TestMobChunksFollowLoadsAndUnloads(t *testing.T) {
	s := revisitServer(t)
	s.SetSpawning(false)
	dim := s.allDims()[0]
	w := dim.w
	at := func(x, z int32) world.ChunkPos { return world.ChunkPos{X: x, Z: z} }
	load := func(ps ...world.ChunkPos) {
		for _, p := range ps {
			w.Acquire(p)
		}
	}
	unload := func(ps ...world.ChunkPos) {
		for _, p := range ps {
			w.Release(p)
		}
		w.FlushSaves()
	}
	var many []world.ChunkPos
	for i := range int32(100) {
		many = append(many, at(i%10+20, i/10+20))
	}
	cows := 0
	steps := []struct {
		name string
		do   func()
	}{
		{"in", func() {
			load(at(0, 0), at(3, 0))
			for _, p := range []world.ChunkPos{at(0, 0), at(3, 0)} {
				s.spawnMobInDim(dim, entity.TypeCow, float64(p.X*16+8), 4, float64(p.Z*16+8), 1, nil)
				cows++
			}
		}},
		{"out", func() { unload(at(3, 0)) }},
		{"out and back in", func() { unload(at(0, 0)); load(at(0, 0)) }},
		{"past the log bound", func() { load(many...); unload(many[:60]...) }},
		{"back in", func() { load(at(3, 0)) }},
	}
	for _, step := range steps {
		step.do()
		s.tickMobs()
		s.tickMobs()
		loaded := map[world.ChunkPos]bool{}
		for _, p := range w.LoadedChunkPositions() {
			loaded[p] = true
		}
		s.mobsMu.Lock()
		for p := range dim.mobs.woken {
			if !loaded[p] {
				t.Errorf("%s: chunk %v woken but unloaded", step.name, p)
			}
		}
		for p := range loaded {
			if _, ok := dim.mobs.woken[p]; !ok {
				t.Errorf("%s: chunk %v loaded but not woken", step.name, p)
			}
		}
		for _, m := range dim.mobs.herd {
			if !loaded[herdChunk(m)] {
				t.Errorf("%s: mob in unloaded chunk %v", step.name, herdChunk(m))
			}
		}
		s.mobsMu.Unlock()
	}
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	if n := len(dim.mobs.herd); n != cows {
		t.Errorf("herd = %d mobs, want %d", n, cows)
	}
}
