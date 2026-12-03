package world

import "testing"

// BenchmarkClearLandPrecipitation measures the sky's visit over dry land in
// clear weather, where only a water source can change.
func BenchmarkClearLandPrecipitation(b *testing.B) {
	w := newTestWorld(b, newFlatGenerator("minecraft:snowy_plains", []flatLayer{{state: stoneState, height: GroundLevel - worldMinY}}))
	b.Cleanup(func() { w.Close() })
	w.Acquire(ChunkPos{})
	w.FlushLighting()
	p := NewPhysics(w)
	changes := make([]BlockChange, 0, 4)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		changes = changes[:0]
		p.tickPrecipitation(int32(i&15), int32(i>>4&15), 1, &changes)
		if len(changes) != 0 {
			b.Fatal("dry land changed in clear weather")
		}
	}
	if w.BlockAt(0, GroundLevel, 0) != airState {
		b.Fatal("the world is not dry")
	}
}
