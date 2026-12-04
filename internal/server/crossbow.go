package server

import (
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func isFireworkRocket(stack protocol.ItemStack) bool {
	return registry.Item(stack.ItemID) == registry.ItemFireworkRocket
}

func (c *client) findCrossbowAmmo() bowFind {
	var found bowFind
	c.player.Inventory(func(inv *player.Inventory) {
		for _, slot := range []int{player.OffHandSlot, player.HotbarSlot + int(inv.Selected)} {
			if stack := inv.Slots[slot]; isFireworkRocket(stack) {
				found = bowFind{slot: slot, stack: stack, ok: true}
				return
			}
		}
	})
	if found.ok {
		return found
	}
	return c.findArrow()
}

func isCrossbow(stack protocol.ItemStack) bool {
	return registry.Item(stack.ItemID) == registry.ItemCrossbow
}

func (c *client) handleUseCrossbow(hand int32) bool {
	if c.player.Vitals().Dead {
		return false
	}
	mode := c.player.GameMode()
	if mode == protocol.GameModeSpectator {
		return false
	}
	held := c.heldItem(hand)
	if !isCrossbow(held) {
		return false
	}
	if len(held.ChargedProjectiles()) > 0 {
		c.fireCrossbow(hand)
		return true
	}
	c.bowMu.Lock()
	defer c.bowMu.Unlock()
	if c.bow.ticks > 0 {
		return true
	}
	c.shieldMu.Lock()
	raised := c.raise.raised
	c.shieldMu.Unlock()
	if raised {
		return false
	}
	if mode != protocol.GameModeCreative && !c.findCrossbowAmmo().ok {
		return false
	}
	c.bow = bowSession{hand: hand, item: held.ItemID, ticks: 1}
	c.updateAppearance(func(a *player.Appearance) { a.Eating = true; a.EatingHand = hand })
	return true
}

func (c *client) chargeCrossbow(hand, item, ticks int32) {
	elapsed := ticks - 2
	held := c.heldItem(hand)
	if held.ItemID != item || !isCrossbow(held) || len(held.ChargedProjectiles()) > 0 {
		return
	}
	duration := rules.CrossbowChargeTicks(held, &rules.EnchContext{Rand: c.ownDice()})
	pos := c.player.Position()
	sounds := rules.ChargingSounds(held)
	play := func(sound protocol.SoundHolder, volume, pitch float32) {
		if sound.ID >= 0 || sound.Name != "" {
			c.srv.broadcastSoundHolder(c.theWorld(), sound, protocol.SoundCategoryPlayer, pos.X, pos.Y, pos.Z, volume, pitch)
		}
	}
	start, mid, load := rules.CrossbowChargeStep(elapsed, duration)
	if start {
		play(sounds.Start, 0.5, 1.0)
	}
	if mid {
		play(sounds.Mid, 0.5, 1.0)
	}
	if load && c.loadCrossbow(hand, held) {
		play(sounds.End, 1.0, float32(1.0/(c.srv.levelRng.Float64()*0.5+1.0)+0.2))
	}
}

func (c *client) loadCrossbow(hand int32, crossbow protocol.ItemStack) bool {
	creative := c.player.GameMode() == protocol.GameModeCreative
	ammo := c.findCrossbowAmmo()
	if !ammo.ok {
		if !creative {
			return false
		}
		ammo = bowFind{stack: protocol.ItemStack{ItemID: int32(registry.ItemArrow), Count: 1}, slot: -1, ok: true}
	}
	drawn, spent := rules.CrossbowDraw(crossbow, ammo.stack, creative, c.itemEnchContext())
	if spent != 0 {
		c.consumeAmmo(ammo, spent)
	}
	if len(drawn) == 0 {
		return false
	}
	crossbow.SetChargedProjectiles(drawn)
	c.setHeld(hand, crossbow)
	return true
}

func (c *client) setHeld(hand int32, stack protocol.ItemStack) {
	var payload []byte
	var visible bool
	c.player.Inventory(func(inv *player.Inventory) {
		slot := rules.SlotOfHand(inv, hand)
		inv.Set(slot, stack)
		payload = inv.WindowSlot(playerWindowID, int32(slot), stack)
		visible = player.VisibleSlot(inv, slot)
	})
	c.send(protocol.IDPlayContainerSlot, payload)
	if visible {
		c.broadcastEquipment()
	}
}

func (c *client) fireCrossbow(hand int32) {
	crossbow := c.heldItem(hand)
	projectiles := crossbow.ChargedProjectiles()
	if len(projectiles) == 0 {
		return
	}
	crossbow.SetChargedProjectiles(nil)
	c.setHeld(hand, crossbow)

	s := c.srv
	rng := s.levelRng
	pos := c.player.Position()
	angles := rules.CrossbowAngles(len(projectiles), rules.CrossbowMaxSpread(crossbow, c.itemEnchContext()))
	anyFirework := slices.ContainsFunc(projectiles, isFireworkRocket)
	power := rules.CrossbowShotPower(anyFirework)
	for i, projectile := range projectiles {
		aimX, aimY, aimZ := entity.CrossbowShotVector(pos.Yaw, pos.Pitch, angles[i])
		vx, vy, vz := entity.ShootVelocity(aimX, aimY, aimZ, power, 1.0, rng)
		firework := isFireworkRocket(projectile)
		if firework {
			s.spawnCrossbowRocket(c.theWorld(), projectile, pos.X,
				pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight-0.15, pos.Z,
				vx, vy, vz, c.player.EntityID, c.player.UUID, false)
			c.shotSoundAndWear(hand, i, firework)
			if c.heldItem(hand).Empty() {
				break
			}
			continue
		}
		yaw, pitch := entity.ArrowAngles(vx, vy, vz)
		pickup := entity.PickupAllowed
		if projectile.Intangible {
			pickup = entity.PickupCreativeOnly
		}
		it := newArrowEntity(s, c.theWorld(),
			pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight-entity.ArrowSpawnBelow, pos.Z,
			vx, vy, vz, yaw, pitch, true, entity.ArrowBaseDamage, pickup,
			c.player.EntityID, c.player.UUID, crossbow, 0)
		armArrow(it, projectile)
		it.arrow.PierceLevel = rules.PiercingLevel(crossbow, projectile, &rules.EnchContext{Rand: s.levelRng})
		it.arrow.HitSound = crossbowHitSound
		s.launchArrowFrom(it, projectile, crossbow)
		c.shotSoundAndWear(hand, i, firework)
		if c.heldItem(hand).Empty() {
			break
		}
	}
	c.shotCrossbowAdvancements(crossbow)
	c.awardItemStat(registry.StatTypeUsed, crossbow.ItemID, 1)
}

func (s *Server) spawnCrossbowRocket(w *world.World, stack protocol.ItemStack, x, y, z, vx, vy, vz float64,
	ownerID int32, ownerUUID uuid.UUID, deferStep bool) {
	yaw, pitch := entity.ArrowAngles(vx, vy, vz)
	rocket := s.newFirework(w, stack, x, y, z, ownerID, ownerUUID, 0)
	rocket.stack = stack
	r := rocket.rocket
	r.ShotAtAngle = true
	r.VX, r.VY, r.VZ = vx, vy, vz
	r.Yaw, r.Pitch = yaw, pitch
	rocket.skipStep = deferStep
	rocket.spawning = len(stack.Enchantments) > 0
	if s.launchFirework(rocket) && rocket.spawning {
		s.spawnEffects(spawnedProjectile{w: rocket.w, typ: protocol.EntityTypeFireworkRocket, body: rocket}, stack, protocol.ItemStack{})
	}
}

func (c *client) shotSoundAndWear(hand int32, index int, firework bool) {
	s := c.srv
	pos := c.player.Position()
	soundPitch := float32(1.0)
	if index > 0 {
		base := float32(0.43)
		if index&1 == 1 {
			base = 0.63
		}
		soundPitch = float32(1.0/(s.levelRng.Float64()*0.5+1.8)) + base
	}
	s.broadcastSoundID(c.theWorld(),
		registry.SoundItemCrossbowShoot, protocol.SoundCategoryPlayer,
		pos.X, pos.Y, pos.Z, 1.0, soundPitch)

	c.wearHeld(hand, rules.CrossbowWearPerShot(firework))
}
