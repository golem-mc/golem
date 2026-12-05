package storage

import (
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
)

const pacingQuiet = 5

func awaitBeats(t *testing.T, srv *server.Server, n int) {
	t.Helper()
	for range n {
		select {
		case <-srv.ChunkBeat():
		case <-time.After(servertest.ExpectTimeout):
			t.Fatalf("no chunk sender pass within %s", servertest.ExpectTimeout)
		}
	}
}

func quietFor(srv *server.Server, c *servertest.Client, n int, see func(id int32)) {
	c.T.Helper()
	awaitBeats(c.T, srv, n)
	c.SettleAndCollect(func(id int32, _ []byte) { see(id) })
}

func joinUnacknowledged(c *servertest.Client) (chunks, batchSize int32) {
	c.T.Helper()
	for packetID, data := range c.Packets(servertest.ExpectTimeout) {
		switch packetID {
		case protocol.IDPlayChunkData:
			chunks++
			r := protocol.NewReader(data)
			if c.JoinChunks == nil {
				c.JoinChunks = map[[2]int32][]byte{}
			}
			c.JoinChunks[[2]int32{r.ReadI32(), r.ReadI32()}] = data
		case protocol.IDPlayChunkBatchFinished:
			batchSize = protocol.NewReader(data).ReadVarInt()
			return chunks, batchSize
		}
	}
	c.T.Fatalf("the join's first chunk batch did not finish within %s", servertest.ExpectTimeout)
	return 0, 0
}

func acknowledge(c *servertest.Client, rate float32) {
	c.T.Helper()
	c.Send(protocol.IDPlayChunkBatchReceived, func(b *protocol.Buffer) {
		b.PutF32(rate)
	})
}

func expectNoChunks(srv *server.Server, c *servertest.Client) {
	c.T.Helper()
	quietFor(srv, c, pacingQuiet, func(id int32) {
		switch id {
		case protocol.IDPlayKeepAlive, protocol.IDPlayUpdateLight:
		default:
			c.T.Fatalf("packet 0x%02X arrived on a stopped stream", id)
		}
	})
}

func expectBatch(c *servertest.Client) int32 {
	c.T.Helper()
	c.ExpectPlay(protocol.IDPlayChunkBatchStart)
	var chunks int32
	for packetID := range c.Packets(servertest.ExpectTimeout) {
		switch packetID {
		case protocol.IDPlayChunkData:
			chunks++
		case protocol.IDPlayChunkBatchFinished:
			return chunks
		}
	}
	c.T.Fatalf("the resumed batch did not finish within %s", servertest.ExpectTimeout)
	return 0
}

func TestUnacknowledgedBatchesHoldTheChunks(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, c := servertest.Dial(t, cfg, func(s *server.Server) { warm(t, s, 0) })
	c.NoBatchAcks = true
	c.ViewAsk = 10
	c.Login("Withholder")
	c.Configure()

	chunks, batchSize := joinUnacknowledged(c)
	if batchSize != 9 {
		t.Errorf("the unacknowledged join's first batch = %d chunks, want the nine the start quota allows", batchSize)
	}
	if chunks != 9 {
		t.Errorf("the unacknowledged join sent %d chunks, want 9", chunks)
	}

	expectNoChunks(srv, c)
}

func TestAnsweredBatchResumesSendingAtTheNamedRate(t *testing.T) {
	t.Parallel()
	_, c := joinPaced(t, "Answerer")

	acknowledge(c, 4)
	if got := expectBatch(c); got != 4 {
		t.Errorf("the first answered batch = %d chunks, want 4", got)
	}
	if got := expectBatch(c); got != 4 {
		t.Errorf("the unacknowledged follow-up batch = %d chunks, want 4", got)
	}
}

func TestAnsweredBatchClampsTheNamedRate(t *testing.T) {
	t.Parallel()
	_, c := joinPaced(t, "Clamper")

	acknowledge(c, 1000)
	if got := expectBatch(c); got != 64 {
		t.Errorf("the batch after a rate of a thousand = %d chunks, want the clamp's 64", got)
	}
}

func setRenderDistance(c *servertest.Client, distance int8) {
	c.T.Helper()
	c.Send(protocol.IDPlayClientInformation, func(b *protocol.Buffer) {
		b.PutString("en_GB")
		b.PutI8(distance)
		b.PutVarInt(0)
		b.PutBool(true)
		b.PutU8(0x7F)
		b.PutVarInt(1)
		b.PutBool(false)
		b.PutBool(true)
		b.PutVarInt(0)
	})
}

func warm(t *testing.T, srv *server.Server, x int32) {
	t.Helper()
	for cx := int32(-10); cx <= 10; cx++ {
		for cz := int32(-10); cz <= 10; cz++ {
			srv.HoldChunk(x+cx*16, cz*16)
		}
	}
}

func joinPaced(t *testing.T, name string, opts ...func(*server.Server)) (*server.Server, *servertest.Client) {
	t.Helper()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, c := servertest.Dial(t, cfg, append([]func(*server.Server){func(s *server.Server) { warm(t, s, 0) }}, opts...)...)
	c.NoBatchAcks = true
	c.ViewAsk = 10
	c.Login(name)
	c.Configure()
	if _, batchSize := joinUnacknowledged(c); batchSize != 9 {
		t.Fatalf("the join's first batch = %d chunks, want 9", batchSize)
	}
	return srv, c
}

func readView(c *servertest.Client, want int) map[[2]int32]bool {
	c.T.Helper()
	seen := map[[2]int32]bool{}
	for packetID, data := range c.Packets(servertest.ExpectTimeout) {
		switch packetID {
		case protocol.IDPlayChunkBatchFinished:
			if len(seen) >= want {
				return seen
			}
			acknowledge(c, 64)
		case protocol.IDPlayChunkData:
			r := protocol.NewReader(data)
			pos := [2]int32{r.ReadI32(), r.ReadI32()}
			if seen[pos] {
				c.T.Errorf("chunk %v sent twice", pos)
			}
			seen[pos] = true
		case protocol.IDPlayUnloadChunk:
			r := protocol.NewReader(data)
			z, x := r.ReadI32(), r.ReadI32()
			c.T.Errorf("chunk (%d, %d) unloaded from a still player's view", x, z)
		}
	}
	c.T.Fatalf("the view was not sent whole: %d of %d chunks", len(seen), want)
	return nil
}
