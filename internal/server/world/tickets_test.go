package world

import "testing"

func TestBlockTickTicketCoverage(t *testing.T) {
	w := newTestWorld(t, NewFlatGenerator())
	t.Cleanup(func() { _ = w.Close() })
	origin := ChunkPos{}
	overlap := ChunkPos{X: 1, Z: 1}
	var release func()

	for _, tc := range []struct {
		name   string
		update func()
	}{
		{"no tickets", func() {}},
		{"entity hold", func() { release = w.HoldEntityTicking(origin) }},
		{"released entity hold", func() { release() }},
		{"radius zero", func() { w.AddTicket(origin, 0) }},
		{"radius one", func() {
			w.RemoveTicket(origin, 0)
			w.AddTicket(origin, 1)
		}},
		{"radius two", func() {
			w.RemoveTicket(origin, 1)
			w.AddTicket(origin, 2)
		}},
		{"overlap", func() { w.AddTicket(overlap, 1) }},
		{"remove one ticket", func() { w.RemoveTicket(origin, 2) }},
		{"timed ticket", func() { w.AddTimedTicket(origin, 2, 10) }},
		{"before expiry", func() { w.ExpireTickets(9) }},
		{"at expiry", func() { w.ExpireTickets(10) }},
		{"remove last ticket", func() { w.RemoveTicket(overlap, 1) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.update()
			for x := int32(-4); x <= 4; x++ {
				for z := int32(-4); z <= 4; z++ {
					pos := ChunkPos{X: x, Z: z}
					want := previousBlockTickTicketCoverage(w, pos)
					if got := w.BlockTickTicketCoverage(pos); got != want {
						t.Errorf("BlockTickTicketCoverage(%+v) = %t, want %t", pos, got, want)
					}
				}
			}
		})
	}
}

func BenchmarkBlockTickTicketCoverage(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	b.Cleanup(func() { _ = w.Close() })
	w.AddTicket(ChunkPos{}, 2)
	w.FlushLighting()

	for _, tc := range []struct {
		name string
		pos  ChunkPos
	}{
		{"entity_center", ChunkPos{}},
		{"edge_2_2", ChunkPos{X: 2, Z: 2}},
		{"miss_8_8", ChunkPos{X: 8, Z: 8}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				w.BlockTickTicketCoverage(tc.pos)
			}
		})
	}
}

func previousBlockTickTicketCoverage(w *World, pos ChunkPos) bool {
	if w.AnyEntityTicketed() && w.ChunkTicketEntityTicking(pos) {
		return true
	}
	if !w.AnyChunkTicketed() {
		return false
	}
	for dx := int32(-1); dx <= 1; dx++ {
		for dz := int32(-1); dz <= 1; dz++ {
			if w.ChunkTicketed(ChunkPos{X: pos.X + dx, Z: pos.Z + dz}) {
				return true
			}
		}
	}
	return false
}
