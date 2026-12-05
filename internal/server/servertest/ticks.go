package servertest

import (
	"errors"
	"fmt"
	"iter"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
)

const TickBarrierPing = 2

type heldClock struct {
	mu      sync.Mutex
	now     time.Time
	permits chan struct{}
}

func (c *heldClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *heldClock) Wait(t time.Time, done <-chan struct{}) bool {
	select {
	case <-c.permits:
	case <-done:
		return false
	}
	c.mu.Lock()
	if t.After(c.now) {
		c.now = t
	}
	c.mu.Unlock()
	return true
}

var heldLoops sync.Map

func heldClockOf(srv *server.Server) *heldClock {
	if c, ok := heldLoops.Load(srv); ok {
		return c.(*heldClock)
	}
	return nil
}

var frozenJoins sync.Map

func FreezeUntilHeld(t *testing.T, srv *server.Server) {
	t.Helper()
	srv.SetTickFrozen(true)
	frozenJoins.Store(srv, true)
	t.Cleanup(func() { frozenJoins.Delete(srv) })
}

func HoldTicks(t *testing.T, srv *server.Server) {
	t.Helper()
	srv.StopTick()
	clock := &heldClock{now: time.Now(), permits: make(chan struct{}, 1)}
	srv.SetTickClock(clock, nil)
	heldLoops.Store(srv, clock)
	t.Cleanup(func() { heldLoops.Delete(srv) })
	srv.StartTick()
	if _, ok := frozenJoins.LoadAndDelete(srv); ok {
		srv.SetTickFrozen(false)
	}
}

func ReleaseTicks(t *testing.T, srv *server.Server) {
	t.Helper()
	if heldClockOf(srv) == nil {
		t.Fatal("releasing the main loop with it not held")
	}
	srv.StopTick()
	srv.SetTickClock(nil, nil)
	heldLoops.Delete(srv)
	srv.StartTick()
}

func SkipTime(t *testing.T, srv *server.Server, d time.Duration) {
	t.Helper()
	clock := heldClockOf(srv)
	if clock == nil {
		t.Fatal("skipping time with the main loop not held")
	}
	clock.mu.Lock()
	clock.now = clock.now.Add(d)
	clock.mu.Unlock()
}

func awaitEnd(t *testing.T, ended <-chan struct{}) {
	t.Helper()
	if ended == nil {
		t.Fatal("waiting on a tick with the main loop stopped")
	}
	timer := time.NewTimer(ExpectTimeout)
	defer timer.Stop()
	select {
	case <-ended:
	case <-timer.C:
		t.Fatalf("the main loop ran no tick for %s", ExpectTimeout)
	}
}

func RunTicks(t *testing.T, srv *server.Server, n int) {
	t.Helper()
	if n <= 0 {
		return
	}
	if clock := heldClockOf(srv); clock != nil {
		for range n {
			ended := srv.TickEnded()
			clock.permits <- struct{}{}
			awaitEnd(t, ended)
		}
		return
	}
	for range n + 1 {
		awaitEnd(t, srv.TickEnded())
	}
}

func UntilTicks(t *testing.T, srv *server.Server, n int, what string, cond func() bool) {
	t.Helper()
	if cond() {
		return
	}
	held := heldClockOf(srv) != nil
	for range n {
		if held {
			RunTicks(t, srv, 1)
		} else {
			awaitEnd(t, srv.TickEnded())
		}
		if cond() {
			return
		}
	}
	if !held {
		awaitEnd(t, srv.TickEnded())
		if cond() {
			return
		}
	}
	t.Fatalf("%s: not within %d ticks", what, n)
}

type TickReader struct {
	T               *testing.T
	Conn            *protocol.Conn
	ReadBy          func(deadline time.Time) (int32, []byte, error)
	Unread          func(packets ...PushedPacket)
	AnswerKeepAlive func(data []byte)
}

func (c *Client) tickReader() TickReader {
	return TickReader{T: c.T, Conn: c.Conn, ReadBy: c.ReadBy, Unread: c.Unread, AnswerKeepAlive: c.AnswerKeepAlive}
}

func sendBarrier(conn *protocol.Conn) error {
	var b protocol.Buffer
	b.PutI64(TickBarrierPing)
	return conn.WritePacket(protocol.IDPlayPingRequest, b.Bytes())
}

func readToBarrier(r TickReader, done bool, see func(id int32, data []byte) bool) bool {
	r.T.Helper()
	var kept []PushedPacket
	deadline := time.Now().Add(ExpectTimeout)
	for {
		id, data, err := r.ReadBy(deadline)
		if err != nil {
			r.T.Fatalf("waiting for the barrier ping's answer: %v", err)
		}
		switch {
		case IsPingAnswer(id, data, TickBarrierPing):
			r.Unread(kept...)
			return done
		case id == protocol.IDPlayKeepAlive:
			r.AnswerKeepAlive(data)
		case done:
			kept = append(kept, PushedPacket{Id: id, Data: data})
		default:
			done = see(id, data)
			if done && id == protocol.IDPlayDisconnect {
				return true
			}
		}
	}
}

func ReadTicksVia(r TickReader, srv *server.Server, n int, see func(id int32, data []byte) bool) bool {
	r.T.Helper()
	if n > 0 {
		if err := sendBarrier(r.Conn); err != nil {
			r.T.Fatalf("send barrier ping: %v", err)
		}
		if readToBarrier(r, false, see) {
			return true
		}
	}
	if heldClockOf(srv) != nil {
		for range max(n, 1) {
			RunTicks(r.T, srv, min(n, 1))
			if err := sendBarrier(r.Conn); err != nil {
				r.T.Fatalf("send barrier ping: %v", err)
			}
			if readToBarrier(r, false, see) {
				return true
			}
		}
		return false
	}

	var (
		mu      sync.Mutex
		stopped bool
		sent    bool
		sentAt  time.Time
		failure error
	)
	quit := make(chan struct{})
	stop := func() (barrierSent bool) {
		mu.Lock()
		defer mu.Unlock()
		if !stopped {
			stopped = true
			close(quit)
		}
		return sent
	}
	defer stop()
	go func() {
		err := func() error {
			if n == 0 {
				return nil
			}
			for range n + 1 {
				ended := srv.TickEnded()
				if ended == nil {
					return errors.New("the main loop is stopped")
				}
				timer := time.NewTimer(ExpectTimeout)
				select {
				case <-ended:
					timer.Stop()
				case <-quit:
					timer.Stop()
					return nil
				case <-timer.C:
					return fmt.Errorf("the main loop ran no tick for %s", ExpectTimeout)
				}
			}
			return nil
		}()
		mu.Lock()
		defer mu.Unlock()
		switch {
		case stopped:
		case err != nil:
			failure = err
		default:
			sent, sentAt = true, time.Now()
			failure = sendBarrier(r.Conn)
		}
	}()

	for {
		mu.Lock()
		deadline := time.Now().Add(ExpectTimeout)
		if sent {
			deadline = sentAt.Add(ExpectTimeout)
		}
		mu.Unlock()
		id, data, err := r.ReadBy(deadline)
		if errors.Is(err, ErrWaitOver) {
			mu.Lock()
			barrierSent, werr := sent, failure
			mu.Unlock()
			if werr != nil {
				r.T.Fatalf("tick barrier: %v", werr)
			}
			if barrierSent {
				r.T.Fatalf("the barrier ping went unanswered for %s", ExpectTimeout)
			}
			continue // still waiting on the ticks, which the watcher bounds
		}
		if err != nil {
			r.T.Fatalf("read packet: %v", err)
		}
		switch {
		case IsPingAnswer(id, data, TickBarrierPing):
			return false
		case id == protocol.IDPlayKeepAlive:
			r.AnswerKeepAlive(data)
			continue
		}
		if !see(id, data) {
			continue
		}
		if id == protocol.IDPlayDisconnect {
			return true
		}
		if stop() {
			readToBarrier(r, true, see)
		}
		return true
	}
}

func (c *Client) ReadTicks(srv *server.Server, n int, see func(id int32, data []byte) bool) bool {
	c.T.Helper()
	return ReadTicksVia(c.tickReader(), srv, n, see)
}

func (r TickReader) ExpectWithinTicks(srv *server.Server, n int, id int32) []byte {
	r.T.Helper()
	var got []byte
	if !ReadTicksVia(r, srv, n, func(gotID int32, data []byte) bool {
		if gotID == id {
			got = data
			return true
		}
		return false
	}) {
		r.T.Fatalf("packet 0x%02X did not arrive within %d ticks", id, n)
	}
	return got
}

func (r TickReader) ExpectNoneWithinTicks(srv *server.Server, n int, bad func(id int32, data []byte) bool) {
	r.T.Helper()
	ReadTicksVia(r, srv, n, func(id int32, data []byte) bool {
		if bad == nil || bad(id, data) {
			r.T.Fatalf("packet 0x%02X arrived within %d ticks, want none: % X", id, n, data)
		}
		return false
	})
}

func (c *Client) ExpectWithinTicks(srv *server.Server, n int, id int32) []byte {
	c.T.Helper()
	return c.tickReader().ExpectWithinTicks(srv, n, id)
}

func (c *Client) ExpectNoneWithinTicks(srv *server.Server, n int, bad func(id int32, data []byte) bool) {
	c.T.Helper()
	c.tickReader().ExpectNoneWithinTicks(srv, n, bad)
}

func PacketIs(ids ...int32) func(id int32, data []byte) bool {
	return func(id int32, _ []byte) bool {
		return slices.Contains(ids, id)
	}
}

func PacketAbout(entityID int32, ids ...int32) func(id int32, data []byte) bool {
	return func(id int32, data []byte) bool {
		return slices.Contains(ids, id) && protocol.NewReader(data).ReadVarInt() == entityID
	}
}

const StreamTimeout = 2 * ExpectTimeout

func (c *Client) Stream() iter.Seq2[int32, []byte] {
	return func(yield func(int32, []byte) bool) {
		c.T.Helper()
		limit := StreamTimeout
		if c.streamTimeout > 0 {
			limit = c.streamTimeout
		}
		deadline := time.Now().Add(limit)
		for {
			id, data, err := c.ReadBy(deadline)
			if errors.Is(err, ErrWaitOver) {
				c.T.Fatalf("the awaited packet did not come within %s", limit)
			}
			if err != nil {
				c.T.Fatalf("read packet: %v", err)
			}
			if id == protocol.IDPlayKeepAlive {
				c.AnswerKeepAlive(data)
				continue
			}
			if !yield(id, data) {
				return
			}
		}
	}
}

func (c *Client) AwaitServed() {
	c.T.Helper()
	AwaitServed(c.T, c.Served)
}

func AwaitServed(t *testing.T, served <-chan struct{}) {
	t.Helper()
	timer := time.NewTimer(ExpectTimeout)
	defer timer.Stop()
	select {
	case <-served:
	case <-timer.C:
		t.Fatalf("the server did not finish with the connection within %s", ExpectTimeout)
	}
}

func (c *Client) AwaitPacket(id int32) []byte {
	c.T.Helper()
	for got, data := range c.Stream() {
		if got == id {
			return data
		}
	}
	return nil // unreachable: Stream ends only by the caller or a failure
}

const (
	KeepAlivePingTicks = 1
	KeepAliveWaitTicks = 40
)

func HoldKeepAlive(t *testing.T, srv *server.Server, timeoutTicks int) {
	t.Helper()
	HoldTicks(t, srv)
	srv.SetKeepAlive(KeepAlivePingTicks*time.Second/20, time.Duration(timeoutTicks)*time.Second/20)
}
