package server

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const burpSound = registry.SoundEntityPlayerBurp

type eatSession struct {
	hand   int32
	item   int32
	use    registry.Consumable
	mode   int32
	ticks  int32
	length int32
}

func (c *client) beginEating(hand int32, use registry.Consumable) {
	c.eatMu.Lock()
	if c.eat.ticks > 0 {
		c.eatMu.Unlock()
		return
	}
	c.shieldMu.Lock()
	raised := c.raise.raised
	c.shieldMu.Unlock()
	if raised {
		c.eatMu.Unlock()
		return
	}
	var item int32
	c.player.Inventory(func(inv *player.Inventory) {
		item = inv.Slots[rules.SlotOfHand(inv, hand)].ItemID
	})
	ticks := rules.ConsumeTicks(use.Seconds)
	instant := ticks == 0
	if instant {
		ticks = 1
	}
	c.eat = eatSession{hand: hand, item: item, use: use, mode: c.player.GameMode(), ticks: ticks, length: ticks}
	c.eatMu.Unlock()
	if !instant {
		c.updateAppearance(func(a *player.Appearance) { a.Eating = true; a.EatingHand = hand })
	}
	c.log.Debug("eating started", "hand", hand, "ticks", ticks)
}

func (c *client) cancelEating() {
	c.eatMu.Lock()
	if c.eat.ticks == 0 {
		c.eatMu.Unlock()
		return
	}
	c.eat.ticks = 0
	c.eatMu.Unlock()
	c.updateAppearance(func(a *player.Appearance) { a.Eating = false })
	c.log.Debug("eating cancelled")
}

func (c *client) eatDue() (use registry.Consumable, hand int32, ok bool, bite bool) {
	v := c.player.Vitals()
	c.eatMu.Lock()
	defer c.eatMu.Unlock()
	if v.Dead || v.GameMode == protocol.GameModeSpectator || v.GameMode != c.eat.mode {
		if c.eat.ticks != 0 {
			c.eat.ticks = 0
			c.updateAppearance(func(a *player.Appearance) { a.Eating = false })
			c.log.Debug("eating cancelled")
		}
		return registry.Consumable{}, 0, false, false
	}
	if c.eat.ticks <= 0 {
		return registry.Consumable{}, 0, false, false
	}
	var inHand int32
	c.player.Inventory(func(inv *player.Inventory) {
		inHand = inv.Slots[rules.SlotOfHand(inv, c.eat.hand)].ItemID
	})
	if inHand != c.eat.item {
		c.eat.ticks = 0
		c.updateAppearance(func(a *player.Appearance) { a.Eating = false })
		c.log.Debug("eating cancelled")
		return registry.Consumable{}, 0, false, false
	}
	// Pass the tick count before decrementing it.
	bite = rules.EatBiteTicks(c.eat.length, c.eat.ticks)
	c.eat.ticks--
	if c.eat.ticks > 0 {
		return c.eat.use, 0, false, bite
	}

	hand = c.eat.hand
	var held protocol.ItemStack
	c.player.Inventory(func(inv *player.Inventory) {
		held = inv.Slots[rules.SlotOfHand(inv, hand)]
	})
	if held.ItemID != c.eat.item {
		c.updateAppearance(func(a *player.Appearance) { a.Eating = false })
		return c.eat.use, 0, false, bite
	}
	return c.eat.use, hand, true, bite
}

func (c *client) finishEating(hand int32, use registry.Consumable) []rules.Hurt {
	held, ok := c.pluginConsume(hand)
	if !ok {
		c.resyncHand(hand)
		c.updateAppearance(func(a *player.Appearance) { a.Eating = false })
		return nil
	}
	c.send(protocol.IDPlayEntityEvent,
		entityEventPayload(c.player.EntityID, protocol.EntityStatusUseFinished))
	hurts := c.consumeMeal(held, use)
	c.finishItemUse(hand, held, itemUseChange{spent: 1}, finishMeal, true)
	c.updateAppearance(func(a *player.Appearance) { a.Eating = false })
	return hurts
}

func (c *client) consumeMeal(held protocol.ItemStack, use registry.Consumable) []rules.Hurt {
	pos := c.player.Position()
	c.srv.broadcastSoundPacketExcept(c.theWorld(), c,
		c.srv.eatBiteSoundAt(use, pos.X, pos.Y, pos.Z))

	c.awardItemStat(registry.StatTypeUsed, held.ItemID, 1)
	c.consumedItemAdvancements(held)
	if food, ok := registry.StackFood(held); ok {
		c.srv.broadcastSoundHolder(c.theWorld(),
			use.Sound, protocol.SoundCategoryNeutral, pos.X, pos.Y, pos.Z, 1.0, c.srv.eatFoodPitch())

		before := c.player.Vitals()
		c.player.UpdateVitals(func(v *player.Vitals) {
			rules.Eat(v, food)
		})
		c.pluginEaten(before, held)
		c.srv.broadcastSoundID(c.theWorld(),
			burpSound, protocol.SoundCategoryPlayer, pos.X, pos.Y, pos.Z, 0.5, c.srv.burpPitch())

	}

	var changes []effect.Change
	var hurts []rules.Hurt
	c.player.UpdateBody(func(v *player.Vitals, effects *effect.Set, a *player.Attributes) {
		if contents, ok := held.PotionContentsOf(); ok {
			changes = rules.DrinkPotion(v, effects, a, contents, held.PotionDurationScaleOf(), &hurts)
		}
		changes = append(changes, rules.ConsumeListeners(v, effects, held)...)
		if len(changes) > 0 {
			rules.UpdateEffectAttributes(a, effects.All())
		}
	})
	c.tellEffects(changes)
	c.applyConsumeEffects(use.Effects)
	ev := rules.GameEventEat
	if use.Drink {
		ev = rules.GameEventDrink
	}
	at := c.player.Position()
	c.srv.gameEvent(c.theWorld(), ev, at.X, at.Y, at.Z, c.gameEventContext(0))

	return hurts
}

func (c *client) applyConsumeEffects(actions []registry.ConsumeEffect) {
	for i := range actions {
		var consumed rules.Consumed
		// Release the player lock before teleporting and finish before sending status.
		c.player.UpdateBody(func(v *player.Vitals, effects *effect.Set, a *player.Attributes) {
			consumed = rules.Consume(v, effects, a, actions[i:i+1], c.ownDice())
			if len(consumed.Changes) > 0 {
				rules.UpdateEffectAttributes(a, effects.All())
			}
		})
		c.tellEffects(consumed.Changes)
		applyConsumeWorldEffects(consumed.WorldActions, c.teleportRandomly, func(sound protocol.SoundHolder) {
			pos := c.player.Position()
			c.srv.playConsumeSound(c.theWorld(), sound, protocol.SoundCategoryPlayer, pos.X, pos.Y, pos.Z)
		})
	}
}

func applyConsumeWorldEffects(actions []registry.ConsumeEffect, teleport func(float32, bool), playSound func(protocol.SoundHolder)) {
	for _, action := range actions {
		switch action.Type {
		case registry.TeleportRandomly:
			teleport(action.Diameter, action.Directional)
		case registry.PlaySound:
			playSound(action.Sound)
		}
	}
}

func (s *Server) playConsumeSound(w *world.World, sound protocol.SoundHolder, category int32, x, y, z float64) {
	s.broadcastSoundHolder(w, sound, category, math.Floor(x)+0.5, math.Floor(y)+0.5, math.Floor(z)+0.5, 1, 1)
}

func (s *Server) eatBiteSoundAt(use registry.Consumable, x, y, z float64) []byte {
	volume, pitch := rules.ConsumableSound(s.soundRng, use.Drink)
	return soundEffectHolderAt(use.Sound, protocol.SoundCategoryPlayer, x, y, z, volume, pitch)
}

func (s *Server) eatFoodPitch() float32 {
	return 1.0 + (s.soundRng.Float32()-s.soundRng.Float32())*0.4
}

func (s *Server) burpPitch() float32 {
	// Keep the bounds as variables so their difference rounds in float32.
	lo, hi := float32(0.9), float32(1.0)
	return float32(s.soundRng.Float32()*(hi-lo)) + lo
}

func (c *client) handleUseEating(hand int32) bool {
	use, ok := c.canEat(c.heldItem(hand))
	if ok {
		c.beginEating(hand, use)
	}
	return ok
}

func (c *client) useBlockConsumable(hand int32, held protocol.ItemStack) bool {
	use, ok := c.canEat(held)
	if !ok {
		return false
	}
	if rules.ConsumeTicks(use.Seconds) > 0 {
		c.awardUsedHeld(hand)
		c.beginEating(hand, use)
		return true
	}
	held, ok = c.pluginConsume(hand)
	if !ok {
		c.resyncHand(hand)
		return false
	}
	for _, hurt := range c.consumeMeal(held, use) {
		c.hurt(hurt.Amount, hurt.DamageType, &damageCause{entityID: c.player.EntityID, killer: &rules.Killer{Name: c.DisplayName()}})
	}
	c.awardItemStat(registry.StatTypeUsed, held.ItemID, 1)
	c.spendHeld(hand)
	return true
}

func (c *client) canEat(held protocol.ItemStack) (registry.Consumable, bool) {
	mode := c.player.GameMode()
	use, ok := registry.StackConsumable(held)
	if !ok || mode == protocol.GameModeSpectator {
		return registry.Consumable{}, false
	}
	if food, ok := registry.StackFood(held); ok && mode != protocol.GameModeCreative {
		if v := c.player.Vitals(); !food.CanAlwaysEat && v.Food >= rules.MaxFood {
			return registry.Consumable{}, false
		}
	}
	return use, true
}

func (c *client) handleReleaseUse() {
	c.cancelEating()
	c.releaseShield()
	c.releaseSpear()
	c.releaseBow()
	c.cancelBrush()
}

func (c *client) stopUsingItem() {
	c.cancelEating()
	c.releaseShield()
	c.releaseSpear()
	c.cancelBow()
	c.cancelBrush()
}

const chorusTeleportSound = registry.SoundItemChorusFruitTeleport

func (c *client) teleportRandomly(diameter float32, directional bool) {
	c.dismountBoat(false)
	c.dismountMinecart(false)
	c.dismountCushion(false)
	w := c.theWorld()
	pos := c.player.Position()
	x, y, z, ok := rules.RandomTeleport(w, pos.X, pos.Y, pos.Z, diameter, c.ownDice())
	if !ok {
		return
	}
	c.srv.gameEvent(w, rules.GameEventTeleport, pos.X, pos.Y, pos.Z, c.gameEventContext(0))
	from := pos
	pos.X, pos.Y, pos.Z = x, y, z
	c.teleport(command.Move{Pos: pos})
	c.tp.mu.Lock()
	c.sendMovement(c.player.Position())
	c.tp.mu.Unlock()
	c.srv.broadcastWorld(w, protocol.IDPlayEntityEvent,
		entityEventPayload(c.player.EntityID, protocol.EntityStatusTeleportParticles))
	c.srv.tellConsumeTeleport(w, from, pos, registry.EntityTypePlayer, directional)
	c.player.UpdateVitals(func(v *player.Vitals) {
		v.FallDistance = 0
		rules.ResetImpulse(v)
	})
}

func (s *Server) tellConsumeTeleport(w *world.World, from, to player.Position, kind registry.EntityType, directional bool) {
	sound, category := chorusTeleportSound, int32(protocol.SoundCategoryPlayer)
	if kind == registry.EntityTypeFox {
		sound, category = registry.SoundEntityFoxTeleport, protocol.SoundCategoryNeutral
	}
	s.broadcastSoundID(w, sound, category, to.X, to.Y, to.Z, 1, 1)
	if directional {
		ox, oy, oz := blockOf(from.X, from.Y, from.Z)
		tx, ty, tz := blockOf(to.X, to.Y, to.Z)
		s.broadcastLevelEvent(w, protocol.WorldEventConsumeTeleport, ox, oy, oz,
			protocol.ClampedPackPosDiff(ox, oy, oz, tx, ty, tz))
	}
}
