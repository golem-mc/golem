package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

const spyglassUseTicks = 1200

func isSpyglassItem(item int32) bool {
	return registry.Item(item) == registry.ItemSpyglass
}

func (c *client) handleUseSpyglass(hand int32) bool {
	if c.player.Vitals().Dead || c.player.GameMode() == protocol.GameModeSpectator {
		return false
	}
	held := c.heldItem(hand)
	if !isSpyglassItem(held.ItemID) {
		return false
	}
	c.bowMu.Lock()
	if c.bow.ticks > 0 {
		c.bowMu.Unlock()
		return false
	}
	c.shieldMu.Lock()
	raised := c.raise.raised
	c.shieldMu.Unlock()
	if raised {
		c.bowMu.Unlock()
		return false
	}
	c.bow = bowSession{hand: hand, item: held.ItemID, ticks: 1, limit: spyglassUseTicks}
	c.bowMu.Unlock()
	c.updateAppearance(func(a *player.Appearance) { a.Eating = true; a.EatingHand = hand })
	c.playSpyglassSound(registry.SoundItemSpyglassUse)
	c.awardItemStat(registry.StatTypeUsed, held.ItemID, 1)
	return true
}

func (c *client) playSpyglassSound(sound registry.Sound) {
	pos := c.player.Position()
	c.srv.broadcastSoundIDExcept(c.theWorld(), c, sound, protocol.SoundCategoryPlayer,
		pos.X, pos.Y, pos.Z, 1, 1)
}
