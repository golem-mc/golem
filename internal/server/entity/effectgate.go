package entity

import "github.com/golem-mc/golem/internal/server/effect"

type EffectGate interface {
	Listening() bool
	Ask(m *Mob, old, now *effect.Instance, cause effect.Cause) (effect.Instance, bool)
}

func (m *Mob) takeEffectCause() effect.Cause {
	c := m.EffectCause
	m.EffectCause = effect.CauseOther
	return c
}

func (m *Mob) askEffect(old *effect.Instance, now *effect.Instance, cause effect.Cause) (effect.Instance, bool) {
	out, ok := m.EffectGate.Ask(m, old, now, cause)
	return out, ok && !m.Dead
}

func (m *Mob) RemoveEffect(id int32) (effect.Change, bool) {
	cause := m.takeEffectCause()
	if m.EffectGate != nil && m.EffectGate.Listening() {
		if old, ok := m.effects.Get(id); ok {
			if _, ok := m.askEffect(&old, nil, cause); !ok {
				return effect.Change{}, false
			}
		}
	}
	change, ok := m.LivingEffects.RemoveEffect(id)
	if ok {
		m.effectChanged(change, false)
	}
	return change, ok
}

func (m *Mob) ClearEffects() []effect.Change {
	cause := m.takeEffectCause()
	if m.EffectGate == nil || !m.EffectGate.Listening() {
		changes := m.LivingEffects.ClearEffects()
		for _, ch := range changes {
			m.effectChanged(ch, false)
		}
		return changes
	}
	var changes []effect.Change
	for _, in := range m.effects.All() {
		old := in
		if _, ok := m.askEffect(&old, nil, cause); !ok {
			continue
		}
		if ch, ok := m.LivingEffects.RemoveEffect(in.ID); ok {
			changes = append(changes, ch)
			m.effectChanged(ch, false)
		}
	}
	return changes
}
