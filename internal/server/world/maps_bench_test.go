package world

import "testing"

// BenchmarkMapUpdateSettled redraws one held scale-0 map's stripe per op over
// settled flat terrain, the per-tick work of a player holding a map.
func BenchmarkMapUpdateSettled(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	for x := int32(-5); x <= 5; x++ {
		for z := int32(-5); z <= 5; z++ {
			w.Acquire(ChunkPos{X: x, Z: z})
		}
	}
	maps := NewMaps(b.TempDir())
	id, _ := maps.Create(DimensionName, 0, 0, 0)
	for s := range uint32(16) {
		maps.Update(id, w, 0.5, 0.5, s)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		maps.Update(id, w, 0.5, 0.5, uint32(i))
	}
}

func BenchmarkMapUpdateOutside(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	maps := NewMaps(b.TempDir())
	id, _ := maps.Create(DimensionName, 0, 0, 0)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		if patch, changed := maps.Update(id, w, 4096.5, 4096.5, uint32(i)); changed {
			b.Fatalf("off-map update changed pixels: %+v", patch)
		}
	}
}
