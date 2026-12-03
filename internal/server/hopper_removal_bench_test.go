package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/google/uuid"
)

func BenchmarkHopperRemovalRecipients(b *testing.B) {
	const players = 50
	for _, tc := range []struct {
		name    string
		viewers int
	}{
		{"none", 0},
		{"one", 1},
		{"all", players},
	} {
		b.Run(tc.name, func(b *testing.B) {
			s, clients := trackingAreaFixture(players, 0, true)
			w := clients[0].theWorld()
			drop := &itemEntity{item: &entity.Item{ID: 300, Dead: true}, w: w, uuid: uuid.UUID{1}}
			for i, c := range clients {
				c.out = &mailbox{c: c, wake: make(chan struct{}, 1)}
				if i < tc.viewers {
					drop.tracked.set(c, nil)
				}
			}
			notify := func() { s.notifyItemsAbsorbed(w, drop, nil) }
			reset := func() {
				s.destroyed = s.destroyed[:0]
				for _, c := range clients {
					c.out.queue = c.out.queue[:0]
					c.out.queued = 0
				}
			}

			notify()
			if !s.itemHasDead || len(s.destroyed) != 1 || s.destroyed[0].id != drop.uuid {
				b.Fatalf("discard bookkeeping: itemHasDead=%t, destroyed=%+v", s.itemHasDead, s.destroyed)
			}
			packets := 0
			for i, c := range clients {
				want := 0
				if i < tc.viewers {
					want = 1
				}
				if got := len(c.out.queue); got != want {
					b.Fatalf("client %d queued %d packets, want %d", i, got, want)
				}
				for _, p := range c.out.queue {
					r := protocol.NewReader(p.data)
					count, id := r.ReadVarInt(), r.ReadVarInt()
					if p.id != protocol.IDPlayRemoveEntities || count != 1 || id != drop.item.ID || r.Err() != nil || r.Remaining() != 0 {
						b.Fatalf("client %d queued packet %#x %x, want removal of item %d", i, p.id, p.data, drop.item.ID)
					}
					packets++
				}
			}
			reset()

			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				notify()
				reset()
			}
			b.ReportMetric(float64(packets), "packets/op")
		})
	}
}
