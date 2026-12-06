package entity

import "testing"

func BenchmarkFlyPathFind(b *testing.B) {
	w := newTestWorld()
	stone := defaultState(b, "minecraft:stone")
	floor(w, -40, -40, 40, 40, 0, stone)
	for y := int32(1); y <= 20; y++ {
		w.set(14, y, 9, stone)
	}
	cases := []struct {
		name     string
		f        *flyMaluses
		from, to Waypoint
	}{
		{"parrot", &parrotFlight, Waypoint{0, 5, 0}, Waypoint{12, 8, 7}},
		{"bee", &beeFlight, Waypoint{0, 5, 0}, Waypoint{20, 6, 15}},
		{"parrotBlocked", &parrotFlight, Waypoint{0, 5, 0}, Waypoint{14, 1, 9}},
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				flyPathFind(w, c.f, c.from, c.to, 1, c.f.pathLength*16)
			}
		})
	}
}
