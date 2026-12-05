package world

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
)

const joinTicks = 200

func TestDistancesFollowTheConfig(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.ViewDistance = 2
	cfg.SimulationDistance = 2

	srv, c := servertest.Dial(t, cfg)
	c.Login("Testificate")
	c.Configure()

	login := protocol.NewReader(c.Expect(protocol.IDPlayLogin))
	login.ReadI32()  // entity ID
	login.ReadBool() // hardcore
	for range login.ReadVarInt() {
		login.ReadString(32767) // dimension names
	}
	login.ReadVarInt() // max players
	if got := login.ReadVarInt(); got != int32(cfg.ViewDistance) {
		t.Errorf("view distance = %d, want %d", got, cfg.ViewDistance)
	}
	if got := login.ReadVarInt(); got != int32(cfg.SimulationDistance) {
		t.Errorf("simulation distance = %d, want %d", got, cfg.SimulationDistance)
	}

	var chunks, batched int32
	batches := 0
	if !c.ReadTicks(srv, joinTicks, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayChunkData:
			chunks++
		case protocol.IDPlayChunkBatchFinished:
			got := protocol.NewReader(data).ReadVarInt()
			if batches == 0 && got > 9 {
				t.Errorf("batch size = %d, want no batch above the nine chunks per tick the server opens at", got)
			}
			batches++
			batched += got
			return chunks >= 7*7
		}
		return false
	}) {
		t.Fatalf("the join sent %d chunks within %d ticks, want %d", chunks, joinTicks, 7*7)
	}
	if chunks != 7*7 || batched != chunks {
		t.Errorf("join sent %d chunks, %d in batches, want %d", chunks, batched, 7*7)
	}
	servertest.UntilTicks(t, srv, joinTicks, "the join's 7x7 chunks held", func() bool { return srv.LoadedChunks() == 7*7 })
}

func TestChunksFollowThePlayer(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, c := servertest.Dial(t, cfg, servertest.FullSimulationDistance)
	c.Login("Testificate")
	c.Configure() // which asks for a render distance of 4
	c.EnterWorld("Testificate")

	servertest.PollUntil(t, 30*time.Second, func() bool { return srv.LoadedChunks() == 21*21 })

	c.Send(protocol.IDPlayPosition, func(b *protocol.Buffer) {
		b.PutF64(16.5)
		b.PutF64(64)
		b.PutF64(0.5)
		b.PutU8(0) // movement flags
	})

	center := protocol.NewReader(c.ExpectPlay(protocol.IDPlayCenterChunk))
	if x, z := center.ReadVarInt(), center.ReadVarInt(); x != 1 || z != 0 {
		t.Errorf("center chunk = (%d, %d), want (1, 0)", x, z)
	}

	dropped, arrived := map[world.ChunkPos]int{}, map[world.ChunkPos]int{}
	for z := int32(-4); z <= 4; z++ {
		dropped[world.ChunkPos{X: -5, Z: z}] = 0
		arrived[world.ChunkPos{X: 6, Z: z}] = 0
	}
	for _, z := range []int32{-5, 5} {
		dropped[world.ChunkPos{X: -4, Z: z}] = 0
		arrived[world.ChunkPos{X: 5, Z: z}] = 0
	}
	batchSize := int32(-1)
	if !c.ReadTicks(srv, 200, func(id int32, data []byte) bool {
		r := protocol.NewReader(data)
		switch id {
		case protocol.IDPlayUnloadChunk:
			z, x := r.ReadI32(), r.ReadI32()
			p := world.ChunkPos{X: x, Z: z}
			if _, ok := dropped[p]; !ok {
				t.Errorf("unloaded chunk (%d, %d), which is not a chunk the view left", x, z)
			}
			dropped[p]++
		case protocol.IDPlayChunkData:
			x, z := r.ReadI32(), r.ReadI32()
			p := world.ChunkPos{X: x, Z: z}
			if _, ok := arrived[p]; !ok {
				t.Errorf("received chunk (%d, %d), which is not a chunk the view gained", x, z)
			}
			arrived[p]++
		case protocol.IDPlayChunkBatchFinished:
			batchSize = r.ReadVarInt()
			return true
		}
		return false
	}) {
		t.Fatal("the chunk batch did not finish")
	}
	for p, n := range dropped {
		if n != 1 {
			t.Errorf("chunk (%d, %d) unloaded %d times, want once", p.X, p.Z, n)
		}
	}
	for p, n := range arrived {
		if n != 1 {
			t.Errorf("chunk (%d, %d) sent %d times, want once", p.X, p.Z, n)
		}
	}
	if batchSize != int32(len(arrived)) {
		t.Errorf("batch size = %d, want %d", batchSize, len(arrived))
	}

	servertest.PollUntil(t, 30*time.Second, func() bool { return srv.LoadedChunks() == 21*21 })

	c.Conn.Close()
	servertest.PollUntil(t, 5*time.Second, func() bool { return srv.LoadedChunks() == 0 })
}
