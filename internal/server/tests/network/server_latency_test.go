package network

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
)

func readLatencyUpdate(c *servertest.Client, id uuid.UUID) int32 {
	c.T.Helper()
	for {
		r := protocol.NewReader(c.AwaitPlay(protocol.IDPlayPlayerInfoUpdate))
		if actions := r.ReadU8(); actions != 0x10 {
			continue
		}
		for range r.ReadVarInt() {
			u := r.ReadUUID()
			latency := r.ReadVarInt()
			if u == id {
				return latency
			}
		}
	}
}

type idleClock struct{ nanos atomic.Int64 }

func (c *idleClock) now() time.Time          { return time.Unix(0, c.nanos.Load()) }
func (c *idleClock) advance(d time.Duration) { c.nanos.Add(int64(d)) }

func TestTabListLatencyFollowsKeepAliveRoundTrip(t *testing.T) {
	t.Parallel()
	clock := servertest.NewStepClock()
	ka := &idleClock{}
	ka.nanos.Store(time.Unix(1_000_000, 0).UnixNano())
	srv, c := servertest.Dial(t, servertest.BlockTestConfig(), func(s *server.Server) {
		s.SetTickClock(clock, nil)
		s.SetKeepAliveClock(ka.now)
	})
	id := c.Login("Pinger")
	c.Configure()
	c.EnterWorld("Pinger")
	srv.SetKeepAlive(time.Second, time.Hour)

	ka.advance(2 * time.Second)
	servertest.StepTicks(t, srv, clock, 1)
	var ping []byte
	for ping == nil {
		pid, data, err := c.ReadBy(time.Now().Add(servertest.ExpectTimeout))
		if err != nil {
			t.Fatalf("waiting for the keep-alive: %v", err)
		}
		if pid == protocol.IDPlayKeepAlive {
			ping = data
		}
	}
	ka.advance(400 * time.Millisecond)
	c.AnswerKeepAlive(ping)
	c.Settle() // the answer is processed before the broadcast tick

	servertest.StepTicks(t, srv, clock, 601)
	got := readLatencyUpdate(c, id)
	if got != 100 {
		t.Errorf("broadcast latency = %d, want 100", got)
	}
}
