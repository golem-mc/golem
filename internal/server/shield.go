package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

type raiseSession struct {
	hand   int32
	item   int32
	group  string // the raised stack's cooldown group, which a disable starts
	blocks registry.BlocksAttacks
	ticks  int32 // elapsed ticks since the raise, 0 on the raising tick
	raised bool
}

func (c *client) handleUseShield(hand int32) bool {
	if c.player.Vitals().Dead || c.player.GameMode() == protocol.GameModeSpectator {
		return false
	}
	held := c.heldItem(hand)
	blocks, ok := registry.StackBlocksAttacks(held)
	if held.Empty() || !ok {
		return false
	}
	c.eatMu.Lock()
	eating := c.eat.ticks > 0
	c.eatMu.Unlock()
	if eating {
		return false
	}
	c.bowMu.Lock()
	drawing := c.bow.ticks > 0
	c.bowMu.Unlock()
	if drawing {
		return false
	}
	c.shieldMu.Lock()
	if c.raise.raised || c.itemCooldownTicks(held) > 0 {
		c.shieldMu.Unlock()
		return false
	}
	c.raise = raiseSession{hand: hand, item: held.ItemID, group: registry.CooldownGroup(held), blocks: blocks, raised: true}
	c.shieldMu.Unlock()
	c.updateAppearance(func(a *player.Appearance) { a.Eating = true; a.EatingHand = hand })
	return true
}

func (c *client) releaseShield() {
	c.shieldMu.Lock()
	if !c.raise.raised {
		c.shieldMu.Unlock()
		return
	}
	c.raise = raiseSession{}
	c.shieldMu.Unlock()
	c.updateAppearance(func(a *player.Appearance) { a.Eating = false })
}

func (c *client) tickShield() {
	v := c.player.Vitals()
	c.shieldMu.Lock()
	before := c.raise
	if c.raise.raised {
		if v.Dead || v.GameMode == protocol.GameModeSpectator {
			c.raise = raiseSession{}
		} else {
			var held int32
			c.player.Inventory(func(inv *player.Inventory) {
				held = inv.Slots[rules.SlotOfHand(inv, c.raise.hand)].ItemID
			})
			if held != c.raise.item {
				c.raise = raiseSession{}
			} else {
				c.raise.ticks++
			}
		}
	}
	after := c.raise
	var ended []string
	for group, ticks := range c.cooldowns {
		if ticks <= 1 {
			delete(c.cooldowns, group)
			if ticks == 1 {
				ended = append(ended, group)
			}
			continue
		}
		c.cooldowns[group] = ticks - 1
	}
	c.shieldMu.Unlock()
	if before.raised && !after.raised {
		c.updateAppearance(func(a *player.Appearance) { a.Eating = false })
	}
	for _, group := range ended {
		c.send(protocol.IDPlayCooldown, newCooldownPayload(group, 0))
	}
}

func (c *client) onCooldown(stack protocol.ItemStack) bool {
	c.shieldMu.Lock()
	defer c.shieldMu.Unlock()
	return c.itemCooldownTicks(stack) > 0
}

func (c *client) itemCooldownTicks(stack protocol.ItemStack) int32 {
	if len(c.cooldowns) == 0 {
		return 0
	}
	return c.cooldowns[registry.CooldownGroup(stack)]
}

func (c *client) startItemCooldown(group string, ticks int32) {
	if group == "" {
		return
	}
	c.shieldMu.Lock()
	if c.cooldowns == nil {
		c.cooldowns = make(map[string]int32)
	}
	c.cooldowns[group] = ticks
	c.shieldMu.Unlock()
	c.send(protocol.IDPlayCooldown, newCooldownPayload(group, ticks))
}

func (c *client) startUseCooldown(stack protocol.ItemStack) {
	if ticks, group, ok := registry.StackUseCooldown(stack); ok {
		c.startItemCooldown(group, ticks)
	}
}

func (c *client) shieldBlocks(damageType registry.DamageType, cause *damageCause, damage float64) (float64, *protocol.SoundHolder) {
	if damage <= 0 || (cause != nil && cause.piercing) {
		return 0, nil
	}
	c.shieldMu.Lock()
	raise := c.raise
	c.shieldMu.Unlock()
	if !raise.raised {
		return 0, nil
	}
	if !c.holdsRaisedItem(raise) {
		return 0, nil
	}
	blocks := &raise.blocks
	if !rules.BlockEngages(blocks, raise.ticks, damageType) {
		return 0, nil
	}
	pos := c.player.Position()
	angle := rules.BlockNoSourceAngle
	if cause != nil {
		angle = rules.BlockAngle(float64(pos.Yaw), pos.X, pos.Z, cause.x, cause.z)
	}
	blocked := rules.ResolveBlockedDamage(blocks, damageType, angle, damage)
	c.awardItemStat(registry.StatTypeUsed, raise.item, 1)
	if wear := rules.BlockItemDamage(blocks, blocked); wear > 0 {
		c.wearHeld(raise.hand, wear)
	}
	if blocked <= 0 {
		return blocked, nil
	}
	if cause != nil && cause.shove && blocked < damage {
		c.blockShove(cause.x, cause.z)
	}
	if cause != nil && cause.disableSeconds > 0 && c.holdsRaisedItem(raise) {
		if ticks := rules.BlockDisableTicks(blocks, cause.disableSeconds); ticks > 0 {
			c.disableShield(ticks, raise.group, blocks.DisableSound)
		}
	}
	return blocked, blocks.BlockSound
}

const blockShoveStrength = 0.5

func (c *client) blockShove(x, z float64) {
	var scale float64
	c.player.Attributes(func(a *player.Attributes) { scale = rules.KnockbackScale(a) })
	if scale == 0 {
		return
	}
	at := c.player.Position()
	ux, uz := rules.KnockbackDirection(x-at.X, z-at.Z, c.srv.levelRng)
	strength := blockShoveStrength * scale
	var vy float64
	if at.OnGround {
		vy = strength
	}
	c.player.Knock(ux*strength, vy, uz*strength, at.OnGround)
}

func shovesOnBlock(t registry.EntityType) bool {
	return t != registry.EntityTypeHoglin && t != registry.EntityTypeZoglin && t != registry.EntityTypeRavager
}

func (c *client) holdsRaisedItem(raise raiseSession) bool {
	var held int32
	c.player.Inventory(func(inv *player.Inventory) {
		held = inv.Slots[rules.SlotOfHand(inv, raise.hand)].ItemID
	})
	return held == raise.item
}

func (c *client) disableShield(ticks int32, group string, sound *protocol.SoundHolder) {
	c.shieldMu.Lock()
	c.raise = raiseSession{}
	c.shieldMu.Unlock()
	c.updateAppearance(func(a *player.Appearance) { a.Eating = false })
	c.startItemCooldown(group, ticks)
	if sound == nil {
		return
	}
	pos := c.player.Position()
	c.srv.broadcastSoundHolder(c.theWorld(),
		*sound, protocol.SoundCategoryPlayer,
		pos.X, pos.Y, pos.Z, 0.8, 0.8+c.srv.soundRng.Float32()*0.4)
}

func (c *client) playShieldBlock(sound *protocol.SoundHolder) {
	if sound == nil {
		return
	}
	pos := c.player.Position()
	c.srv.broadcastSoundHolder(c.theWorld(),
		*sound, protocol.SoundCategoryPlayer,
		pos.X, pos.Y, pos.Z, 1, 0.8+c.srv.soundRng.Float32()*0.4)
}

func newCooldownPayload(group string, ticks int32) []byte {
	var b protocol.Buffer
	b.PutString(group)
	b.PutVarInt(ticks)
	return b.Bytes()
}

func disableSeconds(held protocol.ItemStack) float32 {
	w, _ := registry.StackWeapon(held)
	return w.DisableBlockingSeconds
}

func livingDisableSeconds(kind registry.EntityType, mainHand protocol.ItemStack) float32 {
	if kind == registry.EntityTypeWarden {
		return 5
	}
	return disableSeconds(mainHand)
}
