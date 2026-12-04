package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"slices"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/plugin"
)

type mobHurtGate struct{ s *Server }

func (g mobHurtGate) Listening() bool {
	return g.s.plugins != nil && g.s.plugins.Has(pluginruntime.EntityDamage)
}

func (g mobHurtGate) Ask(p *entity.HurtProbe) {
	s := g.s
	ent := s.mobEntityOf(p.Mob)
	if ent == nil {
		return
	}
	exploder := s.pendingExploder
	s.pendingExploder = nil
	e := &plugin.EntityDamageEvent{
		Entity: pluginLivingHandle(ent.uuid),
		Amount: float32(p.Amount),
		Final:  float32(p.Final),
	}
	// Resolve the source after releasing mobsMu because relatedByID takes it.
	s.askUnlocked(func() {
		e.Source = s.pluginSource(ent.w, p.Type, &damageCause{entityID: p.CauseID, directUUID: p.Direct, exploder: exploder})
		s.plugins.Fire(e)
	})
	if _, live := s.herdOf(ent.w).book[p.Mob]; !live {
		p.Cancel = true
		return
	}
	p.Cancel = e.Cancelled()
	p.Amount = float64(e.Amount)
}

// State read under any released lock may be stale when the listener returns.
func (s *Server) askUnlocked(fn func()) {
	mobsPlain := !s.mobsMu.TryLock()
	if !mobsPlain {
		s.mobsMu.Unlock() // not held after all: nothing to release
	}
	if !s.plugins.OnTick() {
		if mobsPlain {
			s.mobsMu.Unlock()
			defer s.mobsMu.Lock()
		}
		s.plugins.Call(fn)
		return
	}
	held := slices.Clone(s.tickLocks)
	if mobsPlain && !slices.Contains(held, &s.mobsMu) {
		s.mobsMu.Unlock()
		defer s.mobsMu.Lock()
	}
	for _, mu := range slices.Backward(held) {
		mu.Unlock()
	}
	s.tickLocks = s.tickLocks[:0]
	defer func() {
		for _, mu := range held {
			mu.Lock()
		}
		s.tickLocks = append(s.tickLocks, held...)
	}()
	fn()
}

type mobBarterGate struct{ s *Server }

func (g mobBarterGate) Listening() bool {
	return g.s.plugins != nil && g.s.plugins.Has(pluginruntime.PiglinBarter)
}

func (g mobBarterGate) Ask(m *entity.Mob, input protocol.ItemStack, outcome []protocol.ItemStack) []protocol.ItemStack {
	s := g.s
	ent := s.mobEntityOf(m)
	if ent == nil {
		return outcome
	}
	e := &plugin.PiglinBarterEvent{Piglin: pendingMob{id: ent.uuid}, Input: pluginStack(input)}
	for _, st := range outcome {
		e.Outcome = append(e.Outcome, pluginStack(st))
	}
	s.askUnlocked(func() { s.plugins.Fire(e) })
	if e.Cancelled() {
		return nil
	}
	out := make([]protocol.ItemStack, 0, len(e.Outcome))
	for _, st := range e.Outcome {
		if p, ok := pluginProtocolStack(st); ok && !p.Empty() {
			out = append(out, p)
		}
	}
	return out
}

func (s *Server) mobEntityOf(m *entity.Mob) *mobEntity {
	for _, d := range s.allDims() {
		if e := d.mobs.book[m]; e != nil {
			return e
		}
	}
	return nil
}
