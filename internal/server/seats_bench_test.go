package server

import (
	"fmt"
	"testing"
)

// BenchmarkTickSeatsIdle runs the seat pass over many fixtures none of which
// rides.
func BenchmarkTickSeatsIdle(b *testing.B) {
	s, _ := newTrackerBenchServer(b)
	for i := range 2000 {
		x, z := float64(i%45)*2-45, float64(i/45)*2-45
		s.RunRconLine(fmt.Sprintf("summon marker %v 64 %v", x, z))
	}
	s.tickSeats()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickSeats()
	}
}

// BenchmarkTickSeatsRiders runs the seat pass over 500 text displays riding
// cows among 2000 cows.
func BenchmarkTickSeatsRiders(b *testing.B) {
	s, _ := newTrackerBenchServer(b)
	for i := range 2000 {
		x, z := float64(i%45)*2-45, float64(i/45)*2-45
		if i < 500 {
			s.RunRconLine(fmt.Sprintf(`summon cow %v 64 %v {Passengers:[{id:"minecraft:text_display",text:"hi"}]}`, x, z))
		} else {
			s.RunRconLine(fmt.Sprintf("summon cow %v 64 %v", x, z))
		}
	}
	s.tickSeats()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickSeats()
	}
}
