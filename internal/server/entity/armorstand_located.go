package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
)

type standLocated struct {
	cell   [3]int32
	seen   bool
	pieces [6]protocol.ItemStack
	active rules.LocatedState
}

func (s *ArmorStand) EnchEquipment() []rules.EnchPiece {
	return enchEquipment(s.Worn, s.MainHand, s.OffHand, protocol.ItemStack{}, protocol.ItemStack{})[:6]
}

func (s *ArmorStand) Located() *rules.LocatedState { return &s.located.active }

func (s *ArmorStand) locatedActive() bool {
	return !s.located.active.Empty() || rules.HasLocated(s.MainHand) || rules.HasLocated(s.OffHand) ||
		wornEnchanted(&s.Worn)
}

func (s *ArmorStand) locatedStep() int32 {
	l := &s.located
	if !s.locatedActive() {
		l.seen = false
		return 0
	}
	cur := [6]protocol.ItemStack{s.Worn[0], s.Worn[1], s.Worn[2], s.Worn[3], s.MainHand, s.OffHand}
	mask := LocatedTick
	for i := range cur {
		if !cur[i].Equal(l.pieces[i]) {
			mask |= 1 << i
		}
	}
	cell := [3]int32{rules.BlockOf(s.X), rules.BlockOf(s.Y), rules.BlockOf(s.Z)}
	if !l.seen || l.cell != cell {
		mask |= LocatedMoved
	}
	l.cell, l.seen, l.pieces = cell, true, cur
	return mask
}

func wornEnchanted(worn *[4]protocol.ItemStack) bool {
	for i := range worn {
		if rules.HasLocated(worn[i]) {
			return true
		}
	}
	return false
}
