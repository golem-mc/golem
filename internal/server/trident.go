package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const (
	tridentThrowThreshold = 10
	tridentThrowPower     = 2.5
	tridentThrowSpread    = 1.0
)

func (c *client) handleUseTrident(hand int32) bool {
	if c.player.Vitals().Dead {
		return false
	}
	mode := c.player.GameMode()
	if mode == protocol.GameModeSpectator {
		return false
	}
	held := c.heldItem(hand)
	if registry.Item(held.ItemID) != registry.ItemTrident {
		return false
	}
	if rules.NextWearBreaks(held) {
		return false
	}
	if rules.SpinAttackStrength(held, &rules.EnchContext{Rand: c.ownDice()}) > 0 && !c.inWaterOrRain(c.player.Position()) {
		return false
	}
	c.bowMu.Lock()
	defer c.bowMu.Unlock()
	if c.bow.ticks > 0 {
		return true // a draw already running is not started again
	}
	c.shieldMu.Lock()
	raised := c.raise.raised
	c.shieldMu.Unlock()
	if raised {
		return false
	}
	c.bow = bowSession{hand: hand, item: held.ItemID, ticks: 1}
	c.updateAppearance(func(a *player.Appearance) { a.Eating = true; a.EatingHand = hand })
	return true
}

func (c *client) prepareTridentRelease(held protocol.ItemStack, ticks int32) (strength float64, allowed bool) {
	if ticks < tridentThrowThreshold {
		return 0, false
	}
	strength = rules.SpinAttackStrength(held, &rules.EnchContext{Rand: c.ownDice()})
	if strength > 0 && (c.isPassenger() || !c.inWaterOrRain(c.player.Position())) {
		return strength, false
	}
	return strength, !rules.NextWearBreaks(held)
}

func (c *client) releaseTrident(hand int32, held protocol.ItemStack, strength float64) {
	c.awardItemStat(registry.StatTypeUsed, held.ItemID, 1)
	c.wearHeldWith(hand, 1, rules.ProcessDurabilityChangeWithoutBreaking)
	if strength < 0 {
		return
	}
	if strength > 0 {
		c.startSpinAttack(hand, strength)
		c.startUseCooldown(held)
		return
	}
	stack := held
	var remainder protocol.ItemStack
	pickup := entity.PickupCreativeOnly
	if c.player.GameMode() != protocol.GameModeCreative {
		var heldSlot bowFind
		c.player.Inventory(func(inv *player.Inventory) {
			slot := rules.SlotOfHand(inv, hand)
			heldSlot = bowFind{slot: slot, stack: inv.Slots[slot]}
		})
		stack = heldSlot.stack
		if stack.ItemID != held.ItemID || !c.consumeAmmo(heldSlot, 1) {
			return
		}
		remainder = registry.StackUseRemainder(held)
		pickup = entity.PickupAllowed
	}
	stack.Count = 1
	pos := c.player.Position()
	rng := c.srv.levelRng
	aimX, aimY, aimZ := entity.LookVector(pos.Yaw, pos.Pitch)
	vx, vy, vz := entity.ShootVelocity(aimX, aimY, aimZ, tridentThrowPower, tridentThrowSpread, rng)
	yaw, pitch := entity.ArrowAngles(vx, vy, vz)
	movement := c.player.KnownMovement()
	vx += movement.X
	vz += movement.Z
	if !pos.OnGround {
		vy += movement.Y
	}
	x := pos.X
	y := pos.Y + c.dims(c.player.Appearance().Pose).EyeHeight - entity.ArrowSpawnBelow
	z := pos.Z
	c.srv.spawnTrident(c.theWorld(), x, y, z, vx, vy, vz, yaw, pitch,
		pickup, c.player.EntityID, c.player.UUID, stack)
	c.srv.broadcastSoundHolder(c.theWorld(), rules.TridentSound(stack), protocol.SoundCategoryPlayer,
		x, y, z, 1.0, 1.0)
	if !remainder.Empty() && !c.putInHand(hand, remainder, true) {
		c.takeResult(remainder)
	}
	c.startUseCooldown(held)
}
