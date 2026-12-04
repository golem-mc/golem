package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func (c *client) useOnHappyGhast(ent *mobEntity, hand int32, held protocol.ItemStack, sneaking bool) (bool, error) {
	s := c.srv
	s.mobsMu.Lock()
	m := ent.mob
	baby := m.IsBaby()
	equipped := !baby && m.EquipHarness(held)
	harnessed := m.WearsHarness()
	x, y, z, silent := m.X, m.Y, m.Z, m.Silent
	s.mobsMu.Unlock()
	if !baby && !equipped && c.equipOnInteract(ent, hand, held) {
		return true, nil
	}
	switch {
	case equipped:
		c.spendHeld(hand)
		if !silent {
			s.broadcastSoundID(ent.w, registry.SoundEntityHappyGhastEquip, protocol.SoundCategoryNeutral, x, y, z, 1, 1)
		}
	case harnessed && !sneaking:
		s.seatPlayerOnMob(c, ent, false)
	case m.FedBy(held):
		return c.feedMob(ent, hand)
	default:
		return false, nil
	}
	return true, nil
}
