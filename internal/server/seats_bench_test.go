package server

import (
	"fmt"
	"testing"
)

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

func BenchmarkTickSeatsDisplayRiders(b *testing.B) {
	for _, vehicle := range []string{"armor_stand", "interaction"} {
		b.Run(vehicle, func(b *testing.B) {
			s, _ := newTrackerBenchServer(b)
			for i := range 500 {
				x, z := i%25*2-24, i/25*2-20
				s.RunRconLine(fmt.Sprintf(`summon %s %d 65 %d {NoGravity:1b,Passengers:[{id:"minecraft:text_display",text:"hi"}]}`, vehicle, x, z))
			}
			s.tickSeats()
			if got := len(s.bodyMounts); got != 500 {
				b.Fatalf("mounted riders = %d, want 500", got)
			}
			b.ReportAllocs()
			for b.Loop() {
				s.tickSeats()
			}
		})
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
