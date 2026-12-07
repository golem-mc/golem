package server

import (
	"testing"
)

func BenchmarkMarkDormantFar(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	pos := make([][2]float64, 10000)
	for i := range pos {
		pos[i] = [2]float64{float64(2000 + i%100*16 + 8), float64(2000 + i/100*16 + 8)}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		gate := s.newEntityGate()
		n := 0
		for _, p := range pos {
			if gate.ticks(w, p[0], p[1]) {
				n++
			}
		}
		if n != 0 {
			b.Fatalf("%d bodies tick, want 0", n)
		}
	}
}
