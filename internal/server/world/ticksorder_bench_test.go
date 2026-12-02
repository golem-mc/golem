package world

import "testing"

// BenchmarkLoadedChunkTickDrain measures the first due tick after restoring
// one same-time, same-priority block tick from each of 4096 chunks. The saved
// lists each have one entry (sub-tick order -1). Stone visits are no-ops, so
// the fixture needs no terrain or lighting.
func BenchmarkLoadedChunkTickDrain(b *testing.B) {
	const chunks = 4096
	w := newTestWorld(b, NewFlatGenerator())
	b.Cleanup(func() { w.Close() })
	loaded := make([]loadedTick, chunks)
	for i := range loaded {
		loaded[i].savedTick = savedTick{
			id: "minecraft:stone", x: int32(i%64) * 16, y: GroundLevel, z: int32(i/64) * 16,
			delay: 1, seq: -1,
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		b.StopTimer()
		p := NewPhysics(w)
		p.adoptTicks(loaded, nil)
		b.StartTimer()
		p.Tick(1)
		b.StopTimer()
		if len(p.blockBooked) != 0 {
			b.Fatal("restored block ticks did not drain")
		}
	}
}
