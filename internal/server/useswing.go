package server

import (
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

type swingState struct {
	mu       sync.Mutex
	active   bool
	ticks    int
	duration int
}

func (s *swingState) startIfAble(duration int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active && s.ticks > 0 && s.ticks <= s.duration/2 {
		return false
	}
	s.active, s.ticks, s.duration = true, 0, duration
	return true
}

func (s *swingState) tick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.active {
		return
	}
	if s.ticks++; s.ticks-1 > s.duration {
		s.active = false
	}
}

func (c *client) swingDuration(anim registry.SwingAnimation) int {
	haste, fatigue := rules.DigEffects(c.player.Effects())
	switch {
	case haste > 0:
		return int(anim.Duration) - haste
	case fatigue > 0:
		return int(anim.Duration) + fatigue*2
	}
	return int(anim.Duration)
}

type useSwing uint8

const (
	swingNone useSwing = iota
	swingPredicted
	swingServer
)

// Send one swing for a block use. Vanilla sends two on tick zero.
func (c *client) swingForUse(hand int32) {
	if c.useSwing == swingNone {
		return
	}
	if !c.swing.startIfAble(c.swingDuration(registry.DefaultSwingAnimation)) {
		return
	}
	c.attackStrengthTicks.Store(0)
	payload := swingArm(c.player, hand)
	c.srv.broadcastExcept(c, protocol.IDPlaySwingAnimation, payload)
	if c.useSwing == swingServer {
		c.send(protocol.IDPlaySwingAnimation, payload)
	}
}
