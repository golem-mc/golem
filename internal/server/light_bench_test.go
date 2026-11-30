package server

import (
	"io"
	"log/slog"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// BenchmarkBroadcastLight measures one changed sky section reaching twenty
// players, half on the view border and half tracking all eight neighbours.
func BenchmarkBroadcastLight(b *testing.B) {
	s, w := newBlockBenchServer(b, 0)
	dim := s.dimensionOfWorld(w)
	clients := make([]*client, 20)
	for i := range clients {
		p := &player.Player{UUID: uuid.New()}
		c := &client{srv: s, player: p, sentViewWorld: w, sentView: newChunkSet(world.ChunkPos{}, 8)}
		c.dim.Store(dim)
		for x := int32(-1); x <= 1; x++ {
			for z := int32(-1); z <= 1; z++ {
				if i%2 == 0 || x >= 0 {
					c.sentView.add(world.ChunkPos{X: x, Z: z})
				}
			}
		}
		// Drain the queues directly to measure selection, encoding and enqueue
		// without a network writer's scheduling or socket cost.
		c.out = &mailbox{c: c, wake: make(chan struct{}, 1)}
		s.assignPlayerSlot(c)
		s.clients[p.UUID] = c
		clients[i] = c
	}
	s.deferWakes.Store(true)
	changed := []world.LightChange{{Pos: world.ChunkPos{}, Sky: 1 << 17}}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.broadcastLight(w, changed)
		for _, c := range clients {
			clear(c.out.queue)
			c.out.queue = c.out.queue[:0]
			c.out.queued = 0
		}
	}
}

// BenchmarkBroadcastLightCompressed is BenchmarkBroadcastLight's recipients
// with a real writer each at compression threshold 256, timing the
// broadcast and every border recipient's write of one large light update.
func BenchmarkBroadcastLightCompressed(b *testing.B) {
	s, w := newBlockBenchServer(b, 0)
	dim := s.dimensionOfWorld(w)
	conns := make([]*countingConn, 0, 10)
	clients := make([]*client, 20)
	for i := range clients {
		p := &player.Player{UUID: uuid.New()}
		cc := &countingConn{}
		conn := protocol.NewConn(cc)
		conn.EnableCompression(256)
		c := &client{srv: s, player: p, conn: conn, sentViewWorld: w, sentView: newChunkSet(world.ChunkPos{}, 8),
			log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		c.dim.Store(dim)
		for x := int32(-1); x <= 1; x++ {
			for z := int32(-1); z <= 1; z++ {
				if i%2 == 0 || x >= 0 {
					c.sentView.add(world.ChunkPos{X: x, Z: z})
				}
			}
		}
		c.out = &mailbox{c: c, wake: make(chan struct{}, 1), done: make(chan struct{})}
		s.assignPlayerSlot(c)
		s.clients[p.UUID] = c
		clients[i] = c
		if i%2 != 0 {
			conns = append(conns, cc)
		}
	}
	w.FlushLighting()
	w.Relight(8, 8)
	w.TakeLightChanged()
	w.SetBlock(8, 80, 8, registry.BlockGlowstone.DefaultState())
	w.Relight(8, 8)
	w.TakeLightChanged()
	changed := []world.LightChange{{Pos: world.ChunkPos{}, Block: 1 << 10}}
	if n := len(w.UpdateLightPacket(world.ChunkPos{}, 0, 1<<10)); n < 2048 {
		b.Fatalf("light payload is %d bytes, want at least 2048", n)
	}
	s.deferWakes.Store(true)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.broadcastLight(w, changed)
		for _, c := range clients {
			c.out.writeBatch()
		}
	}
	b.StopTimer()
	writes := 0
	for _, cc := range conns {
		writes += cc.writes
	}
	if writes != 10*b.N {
		b.Fatalf("%d writes over %d iterations, want 10 each", writes, b.N)
	}
}
