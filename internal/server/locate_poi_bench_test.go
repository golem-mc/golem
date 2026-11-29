package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
)

// BenchmarkLocatePoiAbsent runs /locate poi over a view distance of loaded
// chunks that hold no point of interest.
func BenchmarkLocatePoiAbsent(b *testing.B) {
	s, w := newCommandBenchServer(b, 0)
	for cx := int32(-10); cx <= 10; cx++ {
		for cz := int32(-10); cz <= 10; cz++ {
			pos := world.ChunkPos{X: cx, Z: cz}
			w.Acquire(pos)
			b.Cleanup(func() { w.Release(pos) })
		}
	}
	w.FlushLighting()
	b.ResetTimer()
	for b.Loop() {
		s.RunRconLine("locate poi minecraft:home")
	}
}
