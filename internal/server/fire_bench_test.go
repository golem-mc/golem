package server

import (
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	burnMinX  = 0
	burnMaxX  = 31
	burnMinZ  = 0
	burnMaxZ  = 31
	burnFloor = world.GroundLevel
	burnTop   = world.GroundLevel + 6
)

const (
	burnTicks      = 200
	fireSpreadSeed = int64(20260226)
)

var (
	planksState    = registry.BlockStates["minecraft:oak_planks"]
	logState       = registry.BlockStates["minecraft:oak_log"]
	leavesState, _ = registry.FindState("minecraft:oak_leaves", map[string]string{
		"distance": "7", "persistent": "true", "waterlogged": "false",
	})
	fireSpreadState = registry.MustState("minecraft:fire", nil)
)

func buildBurnSite(w *world.World) {
	for y := int32(burnFloor); y <= burnTop; y++ {
		for x := int32(burnMinX); x <= burnMaxX; x++ {
			for z := int32(burnMinZ); z <= burnMaxZ; z++ {
				switch {
				case y == burnFloor:
					w.SetBlock(x, y, z, planksState)
				case y > burnFloor+1 && x%8 == 4 && z%8 == 4:
					w.SetBlock(x, y, z, logState)
				case y > burnFloor+2 && x%8 >= 2 && x%8 <= 6 && z%8 >= 2 && z%8 <= 6 &&
					(x%8 >= 3 && x%8 <= 5 || z%8 >= 3 && z%8 <= 5):
					w.SetBlock(x, y, z, leavesState)
				default:
					w.SetBlock(x, y, z, 0)
				}
			}
		}
	}
}

func newBurnServer(b *testing.B) (*Server, *world.World) {
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = b.TempDir()
	cfg.LevelType = TestFlatLevelType
	s, err := newServer(cfg, 1)
	if err != nil {
		b.Fatalf("create server: %v", err)
	}
	s.SetSpawning(false)
	w := s.world

	const holdPad = 16 // the burn's relight boxes reach 15 cells past its own
	var holds []world.ChunkPos
	for cx := world.ChunkOf(float64(burnMinX - holdPad)); cx <= world.ChunkOf(float64(burnMaxX+holdPad)); cx++ {
		for cz := world.ChunkOf(float64(burnMinZ - holdPad)); cz <= world.ChunkOf(float64(burnMaxZ+holdPad)); cz++ {
			holds = append(holds, world.ChunkPos{X: cx, Z: cz})
		}
	}
	for _, pos := range holds {
		w.Acquire(pos)
	}
	b.Cleanup(func() {
		for _, pos := range holds {
			w.Release(pos)
		}
		s.Shutdown()
	})

	buildBurnSite(w)
	w.FlushLighting()
	return s, w
}

func snapshotBurn(s *Server, w *world.World) []world.BlockChange {
	var snap []world.BlockChange
	for y := int32(burnFloor); y <= burnTop; y++ {
		for x := int32(burnMinX); x <= burnMaxX; x++ {
			for z := int32(burnMinZ); z <= burnMaxZ; z++ {
				snap = append(snap, world.BlockChange{
					X: x, Y: y, Z: z, State: s.BlockAt(x, y, z),
				})
			}
		}
	}
	return snap
}

func rebuildBurn(w *world.World, snap []world.BlockChange) {
	for _, ch := range snap {
		if w.BlockAt(ch.X, ch.Y, ch.Z) != ch.State {
			w.SetBlock(ch.X, ch.Y, ch.Z, ch.State)
		}
	}
	<-w.RelightAreaAsync(burnMinX, burnMinZ, burnMaxX, burnMaxZ)
}

func (s *Server) runBurn(w *world.World) (ticks time.Duration, changes, columns int) {
	s.SetPhysicsSeed(fireSpreadSeed)
	for _, p := range [][2]int32{{4, 4}, {12, 4}, {20, 4}, {28, 4},
		{4, 12}, {12, 12}, {20, 12}, {28, 12},
		{4, 20}, {12, 20}, {20, 20}, {28, 20},
		{4, 28}, {12, 28}, {20, 28}, {28, 28}} {
		x, y, z := p[0]-1, int32(burnFloor+4), p[1]
		old := w.BlockAt(x, y, z)
		w.SetBlock(x, y, z, fireSpreadState)
		s.blockChanged(w, x, y, z, old)
	}

	seen := make(map[[2]int32]struct{}, 64)
	for range burnTicks {
		start := time.Now()
		s.world.TickTime()
		base, _ := s.world.Time()
		for _, dim := range s.allDims() {
			tickChanges, falls, primes, effects := dim.physics.Tick(base)
			for _, e := range effects {
				s.tellEffect(dim.w, e)
			}
			s.physicsResults(dim, tickChanges, falls, primes, effects)
			for _, d := range dim.physics.TakeDispenses() {
				s.runDispense(dim.w, d)
			}
			changes += len(tickChanges)
			clear(seen)
			for _, ch := range tickChanges {
				seen[[2]int32{ch.X, ch.Z}] = struct{}{}
			}
			columns += len(seen)
		}
		w.FlushLighting() // safe here: nothing but the bench submits to the pool
		ticks += time.Since(start)
	}
	return ticks, changes, columns
}

func BenchmarkFireSpread(b *testing.B) {
	s, w := newBurnServer(b)
	snap := snapshotBurn(s, w)
	b.Cleanup(func() {
		w.FlushSaves()
	})
	b.ReportAllocs()
	var (
		ticks   int
		changes int
		columns int
		tickNs  time.Duration
	)
	for range b.N {
		b.StopTimer()
		rebuildBurn(w, snap)
		b.StartTimer()

		tickDur, c, cols := s.runBurn(w)
		ticks += burnTicks
		changes += c
		columns += cols
		tickNs += tickDur
	}
	b.ReportMetric(float64(tickNs.Milliseconds())/float64(ticks), "tick-ms")
	b.ReportMetric(float64(changes)/float64(ticks), "changes/tick")
	b.ReportMetric(float64(columns)/float64(ticks), "columns/tick")
}
