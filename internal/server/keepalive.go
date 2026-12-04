package server

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
)

const (
	defaultKeepAliveInterval = 15 * time.Second

	defaultKeepAliveTimeout = 15 * time.Second
)

type keepAliveTicker struct {
	mu      sync.Mutex
	pending int64 // ID of the unanswered keep-alive, or 0 if there is none
	sentAt  time.Time
	started bool
	latency int32

	lastPing time.Time
	err      error
}

func (k *keepAliveTicker) start(now time.Time) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.started = true
	k.lastPing = now
}

func (k *keepAliveTicker) tick(now time.Time, interval, timeout time.Duration, send func(id int64)) error {
	k.mu.Lock()
	if !k.started {
		k.mu.Unlock()
		return nil
	}
	if k.pending != 0 {
		if now.Sub(k.sentAt) >= timeout {
			k.mu.Unlock()
			return fmt.Errorf("client did not answer keep-alive within %s", timeout)
		}
		k.mu.Unlock()
		return nil
	}
	if now.Sub(k.lastPing) < interval {
		k.mu.Unlock()
		return nil
	}
	k.pending = rand.Int64() | 1 // never 0, which marks "nothing pending"
	k.sentAt = now
	k.lastPing = now
	id := k.pending
	k.mu.Unlock()

	send(id)
	return nil
}

func (c *client) sendPlayKeepAlive(id int64) {
	var b protocol.Buffer
	b.PutI64(id)
	c.send(protocol.IDPlayKeepAlive, b.Bytes())
}

// Send on a separate goroutine to avoid waiting on the connection's registry writes.
func (c *client) sendConfigKeepAlive(id int64) {
	c.configPingMu.Lock()
	defer c.configPingMu.Unlock()
	if !c.configPingOpen {
		return
	}
	var b protocol.Buffer
	b.PutI64(id)
	_ = c.conn.WritePacket(protocol.IDConfigKeepAlive, b.Bytes())
}

func (k *keepAliveTicker) armReadDeadline(set func(time.Time) error, now time.Time, timeout time.Duration) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.pending != 0 {
		return set(time.Now().Add(timeout - now.Sub(k.sentAt)))
	}
	return set(time.Time{})
}

// Wait for in-flight ticks and writes before entering play.
func (c *client) startConfigKeepAlives() (stop func()) {
	c.configPingMu.Lock()
	c.configPingOpen = true
	c.configPingMu.Unlock()
	c.configTickMu.Lock()
	c.configTicking = true
	c.configTickMu.Unlock()
	c.srv.configMu.Lock()
	if c.srv.configClients == nil {
		c.srv.configClients = map[*client]struct{}{}
	}
	c.srv.configClients[c] = struct{}{}
	c.srv.configMu.Unlock()
	return func() {
		c.srv.configMu.Lock()
		delete(c.srv.configClients, c)
		c.srv.configMu.Unlock()
		c.configTickMu.Lock()
		c.configTicking = false
		c.configTickMu.Unlock()
		c.configPingMu.Lock()
		c.configPingOpen = false
		c.configPingMu.Unlock()
	}
}

func (s *Server) tickConfigKeepAlives(now time.Time) {
	s.configMu.Lock()
	clients := slices.Collect(maps.Keys(s.configClients))
	s.configMu.Unlock()
	timeout := time.Duration(s.keepAliveTimeout.Load())
	interval := time.Duration(s.keepAliveInterval.Load())
	for _, c := range clients {
		c.configTickMu.Lock()
		if c.configTicking {
			_ = c.keepAlive.tick(now, interval, timeout, func(id int64) {
				go c.sendConfigKeepAlive(id)
			})
			_ = c.keepAlive.armReadDeadline(c.conn.SetReadDeadline, now, timeout)
		}
		c.configTickMu.Unlock()
	}
}

func (s *Server) keepAliveClock() time.Time {
	if s.keepAliveNow != nil {
		return s.keepAliveNow()
	}
	return s.loopClock().Now()
}

func (k *keepAliveTicker) answer(id int64, now time.Time) (latency int32, ok bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.pending != 0 && id == k.pending {
		k.pending = 0
		k.latency = (k.latency*3 + int32(now.Sub(k.sentAt).Milliseconds())) / 4
		return k.latency, true
	}
	return 0, false
}

func (c *client) handleKeepAliveAnswer(k *keepAliveTicker, r *protocol.Reader) error {
	id := r.ReadI64()
	if err := r.Err(); err != nil {
		return c.decodeFailure("keep_alive", err)
	}
	if latency, ok := k.answer(id, c.srv.keepAliveClock()); ok {
		if c.player != nil {
			c.player.SetLatency(latency)
		}
		return nil
	}
	return c.disconnect(
		fmt.Errorf("client answered a keep-alive it was not sent"),
		protocol.Text{Translate: "disconnect.timeout"})
}

func (k *keepAliveTicker) retryTimeout(now time.Time) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.pending != 0 {
		k.sentAt = now
	}
}

func (k *keepAliveTicker) setFailure(err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.err = err
}

func (k *keepAliveTicker) failure() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.err
}
