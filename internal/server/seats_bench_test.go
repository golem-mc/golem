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

func BenchmarkTickSeatsNestedRiders(b *testing.B) {
	s, _ := newTrackerBenchServer(b)
	for i := range 100 {
		x, z := float64(i%10)*2-10, float64(i/10)*2-10
		const chain = `{NoAI:1b,Passengers:[{id:"armor_stand",Passengers:[{id:"armor_stand"}]}]}`
		if got := s.RunRconLine(fmt.Sprintf("summon pig %v 64 %v %s", x, z, chain)); len(got) != 1 || got[0].Translate != "commands.summon.success" {
			b.Fatalf("summon nested riders: %v", got)
		}
	}
	s.tickSeats()
	if got := len(s.bodyMounts); got != 200 {
		b.Fatalf("mounted riders = %d, want 200", got)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickSeats()
	}
}
