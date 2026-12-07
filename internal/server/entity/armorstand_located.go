package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

type locatedTrack struct {
	cell   [3]int32
	seen   bool
	pieces [8]protocol.ItemStack
	active rules.LocatedState
}

func (l *locatedTrack) step(pieces []rules.EnchPiece, x, y, z float64) int32 {
	var mask int32
	for i, p := range pieces {
		if !p.Stack.Equal(l.pieces[i]) {
			mask |= 1 << i
		}
		l.pieces[i] = p.Stack
		if mask&LocatedTick != 0 || !p.Stack.Enchanted() {
			continue
		}
		for id := range p.Stack.Enchantments {
			if def, ok := registry.EnchantmentEffectsByID(id); ok && len(def.Effects.Tick) > 0 && def.MatchesSlot(p.Slot) {
				mask |= LocatedTick
				break
			}
		}
	}
	cell := [3]int32{rules.BlockOf(x), rules.BlockOf(y), rules.BlockOf(z)}
	if !l.seen || l.cell != cell {
		mask |= LocatedMoved
	}
	l.cell, l.seen = cell, true
	return mask
}

func (s *ArmorStand) EnchEquipment() []rules.EnchPiece {
	return enchEquipment(s.Worn, s.MainHand, s.OffHand)
}

func (s *ArmorStand) Located() *rules.LocatedState { return &s.located.active }

func (s *ArmorStand) locatedActive() bool {
	return !s.located.active.Empty() || rules.HasLocated(s.MainHand) || rules.HasLocated(s.OffHand) ||
		wornEnchanted(&s.Worn)
}

func (s *ArmorStand) locatedStep() int32 {
	if !s.locatedActive() {
		s.located.seen = false
		return 0
	}
	return s.located.step(s.EnchEquipment(), s.X, s.Y, s.Z)
}

func wornEnchanted(worn *[4]protocol.ItemStack) bool {
	for i := range worn {
		if rules.HasLocated(worn[i]) {
			return true
		}
	}
	return false
}

func (m *Mannequin) Located() *rules.LocatedState { return &m.located.active }

func (m *Mannequin) locatedActive() bool {
	return !m.located.active.Empty() || rules.HasLocated(m.MainHand) || rules.HasLocated(m.OffHand) ||
		rules.HasLocated(m.Body) || rules.HasLocated(m.Saddle) || wornEnchanted(&m.Worn)
}

func (m *Mannequin) locatedStep() int32 {
	if !m.locatedActive() {
		m.located.seen = false
		return 0
	}
	return m.located.step(m.EnchEquipment(), m.X, m.Y, m.Z)
}
