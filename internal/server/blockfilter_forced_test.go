package server

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func forceSquare(w *world.World, side int32, forced bool) {
	for x := range side {
		for z := range side {
			w.SetChunkForced(world.ChunkPos{X: x, Z: z}, forced)
		}
	}
}

// BenchmarkBlockFilterForced measures building the block tick filter and querying one chunk.
func BenchmarkBlockFilterForced(b *testing.B) {
	for _, side := range []int32{0, 4, 16} {
		b.Run(fmt.Sprintf("forced=%d", side*side), func(b *testing.B) {
			s, w := newBlockBenchServer(b, 1)
			forceSquare(w, side, true)
			dim := s.dimensionOfWorld(w)
			gate := s.newEntityGate()
			gate.blockFilter(dim)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if gate.blockFilter(dim)(world.ChunkPos{}) != (side > 0) {
					b.Fatal("unexpected filter result")
				}
			}
		})
	}
}

func TestBlockFilterTracksForcedChunks(t *testing.T) {
	s, w := newBlockBenchServer(t, 1)
	dim := s.dimensionOfWorld(w)
	gate := s.newEntityGate()
	far := world.ChunkPos{X: 40, Z: 40}

	// Pre-existing forced chunks are seen by the first filter.
	w.SetChunkForced(far, true)
	first := gate.blockFilter(dim)
	if !first(far) {
		t.Fatal("first filter misses a chunk forced before it was built")
	}
	again := gate.blockFilter(dim)
	if !again(far) || !first(far) {
		t.Fatal("unchanged forced set lost a chunk")
	}

	// Unforce: the new filter drops it, the old closure keeps its own snapshot.
	w.SetChunkForced(far, false)
	if gate.blockFilter(dim)(far) {
		t.Fatal("filter after unforce still ticks the chunk")
	}
	if !first(far) {
		t.Fatal("an earlier filter's set was mutated")
	}

	// Force again: the new filter sees it, the unforced-era filter does not.
	empty := gate.blockFilter(dim)
	w.SetChunkForced(far, true)
	if empty(far) {
		t.Fatal("a filter built before the force sees it")
	}
	if !gate.blockFilter(dim)(far) {
		t.Fatal("filter after force misses the chunk")
	}
}

func TestBlockFilterTakesCurrentPlayerCentres(t *testing.T) {
	s, w := newBlockBenchServer(t, 1)
	dim := s.dimensionOfWorld(w)
	w.SetChunkForced(world.ChunkPos{X: 40, Z: 40}, true)
	gate := s.newEntityGate()
	gate.blockFilter(dim)
	gate.centres = map[*world.World][]world.ChunkPos{w: {{X: 100, Z: 100}}}
	f := gate.blockFilter(dim)
	if !f(world.ChunkPos{X: 100, Z: 100}) {
		t.Fatal("filter ignores the current player centre")
	}
	if !f(world.ChunkPos{X: 40, Z: 40}) {
		t.Fatal("forced chunk lost when centres changed")
	}
}

// TestBlockTickKeyStaleAfterRacingForce checks that a chunk forced after the
// area key is read and before the filter is built is reported as a change on
// the next call, so the visit parked meanwhile is released.
func TestBlockTickKeyStaleAfterRacingForce(t *testing.T) {
	s, w := newBlockBenchServer(t, 1)
	dim := s.dimensionOfWorld(w)
	gate := s.newEntityGate()
	far := world.ChunkPos{X: 40, Z: 40}

	s.blockTickAreaChanged(dim, gate)
	if s.blockTickAreaChanged(dim, gate) {
		t.Fatal("unchanged area reported as changed")
	}
	// The key is read, then a console command forces the chunk, then the
	// filter is built: it accepts the chunk while the key predates the force.
	s.blockTickAreaChanged(dim, gate)
	w.SetChunkForced(far, true)
	if !gate.blockFilter(dim)(far) {
		t.Fatal("filter built after the force refuses the chunk")
	}
	if !s.blockTickAreaChanged(dim, gate) {
		t.Fatal("key read before the force did not report a change on the next tick")
	}
}

// TestParkedSandFallsAfterRacingForce parks a due sand visit in a loaded
// chunk outside any ticking area, then forces the chunk just after the
// physics pass captured the forced set. The sand starts falling on the next
// tick with no player movement or other ticket change.
func TestParkedSandFallsAfterRacingForce(t *testing.T) {
	s, w := newBlockBenchServer(t, -1)
	dim := s.dimensionOfWorld(w)
	far := world.ChunkPos{X: 40, Z: 40}
	w.Acquire(far)
	t.Cleanup(func() { w.Release(far) })
	x, y, z := far.X*16+1, int32(100), far.Z*16+1
	w.SetBlock(x, y, z, registry.BlockSand.DefaultState())
	dim.physics.NotifyChanged(x, y, z, registry.BlockAir.DefaultState())
	tick := func() {
		s.world.TickTime()
		s.tickPhysics()
	}
	tick()
	if w.BlockAt(x, y, z) != registry.BlockSand.DefaultState() {
		t.Fatal("sand moved in a chunk outside the ticking area")
	}
	s.afterFilterSnapshot = func() {
		s.afterFilterSnapshot = nil
		w.SetChunkForced(far, true)
	}
	tick() // the force lands after this tick's filter was built
	tick()
	if w.BlockAt(x, y, z) == registry.BlockSand.DefaultState() {
		t.Fatal("parked sand visit not released after the chunk was forced")
	}
}
