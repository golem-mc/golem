package world

import (
	"testing"

	"github.com/golem-mc/golem/registry"
)

// BenchmarkChunkTicks times the snapshot of a chunk with queued block and
// fluid ticks, which runs under the physics mutex.
func BenchmarkChunkTicks(b *testing.B) {
	w, err := NewWorld(b.TempDir(), NewFlatGenerator())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { w.Close() })
	w.Acquire(ChunkPos{})
	p := NewPhysics(w)
	water := fluidType(fluidWater)<<1 | 1
	p.mu.Lock()
	for i := range 256 {
		x, z := int32(i%16), int32(i/16)
		p.insertTick(scheduledTick{pos: blockKey{x, GroundLevel, z}, fluid: water, due: int64(100 - i%50)})
		p.insertTick(scheduledTick{pos: blockKey{x, GroundLevel + 1, z}, block: registry.BlockAir, due: int64(100 - i%40)})
	}
	p.mu.Unlock()
	b.ReportAllocs()
	for b.Loop() {
		p.chunkTicks(ChunkPos{})
	}
}
