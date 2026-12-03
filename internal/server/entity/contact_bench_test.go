package entity

import "testing"

func openGroundZombie(tb testing.TB) (testWorld, *Mob) {
	w := newTestWorld()
	floor64(w, tb)
	// The box straddles both block edges, so contact scans cover several cells.
	m := aimless(NewMob(TypeZombie, 1, 1, 64, 1, 3))
	for range 3 {
		m.Tick(w, nil)
	}
	return w, m
}

func BenchmarkMobContact(b *testing.B) {
	w, m := openGroundZombie(b)
	view := new(tickView)
	var events []MobEvent
	b.ReportAllocs()
	for b.Loop() {
		events = m.tickInto(events[:0], view, &w, nil, nil)
	}
}
