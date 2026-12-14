package server

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/metrics"
)

const maxDebugSubscriptions = 32

func (c *client) handleDebugSubscriptionRequest(r *protocol.Reader) error {
	n := r.ReadVarInt()
	if n < 0 || n > maxDebugSubscriptions {
		return c.decodeFailure("debug_subscription_request",
			fmt.Errorf("debug subscription request of %d entries out of range (max %d)", n, maxDebugSubscriptions))
	}
	var mask uint32
	for i := int32(0); i < n && r.Err() == nil; i++ {
		id := r.ReadVarInt()
		if id < 0 || id >= protocol.DebugSubscriptionCount {
			return c.decodeFailure("debug_subscription_request",
				fmt.Errorf("debug subscription %d is not a registry entry", id))
		}
		mask |= debugSubBit(id)
	}
	if err := r.Err(); err != nil {
		return c.decodeFailure("debug_subscription_request", err)
	}
	c.debugSubs.Store(mask)
	c.srv.refreshDebugSubsMask()
	return nil
}

func (s *Server) sendTickSamples(now time.Time) {
	if !s.hasDebugSub(protocol.DebugSubscriptionTickTime) {
		return
	}
	bit := debugSubBit(protocol.DebugSubscriptionTickTime)
	var to []*client
	s.mu.RLock()
	for _, c := range s.clients {
		if c.debugSubs.Load()&bit != 0 {
			to = append(to, c)
		}
	}
	s.mu.RUnlock()
	if len(to) == 0 {
		return
	}
	sample, ok := s.metrics.DebugSample(now)
	if !ok {
		return
	}
	data := debugSamplePayload(sample[:], protocol.DebugSampleTickTime)
	for _, c := range to {
		if s.ops.listed(c.profile.UUID) {
			c.send(protocol.IDPlayDebugSample, data)
		}
	}
}

func debugSamplePayload(sample []int64, sampleType int32) []byte {
	var b protocol.Buffer
	b.PutVarInt(int32(len(sample)))
	for _, v := range sample {
		b.PutI64(v)
	}
	b.PutVarInt(sampleType)
	return b.Bytes()
}

func (ws worldScope) ServerDir() string { return filepath.Dir(ws.srv.configPath) }

func (ws worldScope) Metrics() *metrics.Recorder { return ws.srv.metrics }
