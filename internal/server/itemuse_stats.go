package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func (c *client) awardUsedHeld(hand int32) {
	c.awardItemStat(registry.StatTypeUsed, c.heldItem(hand).ItemID, 1)
}

func (c *client) awardWeaponHit(held protocol.ItemStack) {
	if registry.StackDamagePerAttack(held) > 0 {
		c.awardItemStat(registry.StatTypeUsed, held.ItemID, 1)
	}
}
