package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/google/uuid"
)

// BenchmarkSquidInk covers a squirt from the pending hurt through packet framing.
func BenchmarkSquidInk(b *testing.B) {
	const watchers = 4
	s := &Server{clients: make(map[uuid.UUID]*client, watchers)}
	s.deferWakes.Store(true)
	dim := &dimension{w: &world.World{}}
	var recipients [watchers]*client
	for i := range recipients {
		p := &player.Player{UUID: uuid.UUID{byte(i + 1)}}
		p.SetPosition(player.Position{X: float64(i), Y: 64})
		c := &client{srv: s, player: p, conn: protocol.NewConn(&countingConn{})}
		c.conn.EnableCompression(256)
		c.out = &mailbox{c: c}
		c.dim.Store(dim)
		s.assignPlayerSlot(c)
		s.clients[p.UUID] = c
		recipients[i] = c
	}
	m := entity.NewMob(entity.TypeSquid, 1, 0, 62, 0, 1)

	b.ReportAllocs()
	for b.Loop() {
		m.Squirt = true
		s.sendInk(dim.w, m.Type, takeInk(m))
		for _, c := range recipients {
			if !c.out.writeBatch() {
				b.Fatal("write failed")
			}
		}
	}
}
