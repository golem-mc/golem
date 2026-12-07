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

	w.SetChunkForced(far, true)
	first := gate.blockFilter(dim)
	if !first(far) {
		t.Fatal("first filter misses a chunk forced before it was built")
	}
	again := gate.blockFilter(dim)
	if !again(far) || !first(far) {
		t.Fatal("unchanged forced set lost a chunk")
	}

	w.SetChunkForced(far, false)
	if gate.blockFilter(dim)(far) {
		t.Fatal("filter after unforce still ticks the chunk")
	}
	if !first(far) {
		t.Fatal("an earlier filter's set was mutated")
	}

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
	gate.worlds[w] = gateWorld{w: w, centres: []world.ChunkPos{{X: 100, Z: 100}}}
	f := gate.blockFilter(dim)
	if !f(world.ChunkPos{X: 100, Z: 100}) {
		t.Fatal("filter ignores the current player centre")
	}
	if !f(world.ChunkPos{X: 40, Z: 40}) {
		t.Fatal("forced chunk lost when centres changed")
	}
}

func TestParkedSandFallsAfterRacingForce(t *testing.T) {
	s, w := newBlockBenchServer(t, -1) // holds only chunk (-1, -1)
	dim := s.dimensionOfWorld(w)
	target := world.ChunkPos{X: -1, Z: -1}
	x, y, z := int32(-15), int32(100), int32(-15)
	w.SetBlock(x, y, z, registry.BlockSand.DefaultState())
	dim.physics.NotifyChanged(x, y, z, registry.BlockAir.DefaultState())
	sand := registry.BlockSand.DefaultState()
	tick := func(afterFilter func(*dimension)) {
		s.world.TickTime()
		s.tickPhysics(afterFilter)
	}
	for range 2 {
		tick(nil)
	}
	if w.BlockAt(x, y, z) != sand {
		t.Fatal("sand moved in a chunk outside the ticking area")
	}
	tick(func(d *dimension) {
		if d == dim {
			w.SetChunkForced(target, true)
		}
	}) // the force lands after this tick's filter was built
	if w.BlockAt(x, y, z) != sand {
		t.Fatal("sand moved on the racing tick")
	}
	tick(nil)
	if w.BlockAt(x, y, z) == sand {
		t.Fatal("parked sand visit not released after the chunk was forced")
	}
}
