package entity

import "testing"

func BenchmarkHappyGhastTick(b *testing.B) {
	w := newTestWorld()
	m := NewMob(TypeHappyGhast, 1, 0.5, 64.5, 0.5, 1)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		// Alternate between two homes to measure setting and keeping one.
		if i%32 == 0 {
			m.SetPos(0.5+float64(i/32%2)*100, 64.5, 0.5)
		}
		m.tick(w, nil, nil)
	}
}
