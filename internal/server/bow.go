package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

type bowSession struct {
	hand  int32
	item  int32
	ticks int32
	limit int32
}

const bowMinPower = 0.1

func (c *client) handleUseBow(hand int32) bool {
	if c.player.Vitals().Dead {
		return false
	}
	mode := c.player.GameMode()
	if mode == protocol.GameModeSpectator {
		return false
	}
	held := c.heldItem(hand)
	if registry.Item(held.ItemID) != registry.ItemBow {
		return false
	}
	creative := mode == protocol.GameModeCreative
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
	if !creative && !c.findArrow().ok {
		return false
	}
	c.bow = bowSession{hand: hand, item: held.ItemID, ticks: 1}
	c.updateAppearance(func(a *player.Appearance) { a.Eating = true; a.EatingHand = hand })
	return true
}

type bowFind struct {
	slot  int
	stack protocol.ItemStack
	ok    bool
}

func (c *client) findArrow() bowFind {
	var found bowFind
	c.player.Inventory(func(inv *player.Inventory) {
		for _, slot := range []int{player.OffHandSlot, player.HotbarSlot + int(inv.Selected)} {
			if stack := inv.Slots[slot]; !stack.Empty() && registry.Item(stack.ItemID).InTag(registry.ItemTagIDArrows) {
				found = bowFind{slot: slot, stack: stack, ok: true}
				return
			}
		}
		for _, run := range [][2]int{{player.HotbarSlot, player.HotbarSlots}, {player.MainSlot, player.MainInvSlots - player.HotbarSlots}} {
			for slot := run[0]; slot < run[0]+run[1]; slot++ {
				if stack := inv.Slots[slot]; !stack.Empty() && registry.Item(stack.ItemID).InTag(registry.ItemTagIDArrows) {
					found = bowFind{slot: slot, stack: stack, ok: true}
					return
				}
			}
		}
	})
	return found
}

func (c *client) tickBowDraw() {
	c.bowMu.Lock()
	if c.bow.ticks <= 0 {
		c.bowMu.Unlock()
		return
	}
	if c.player.Vitals().Dead {
		c.bow.ticks = 0
		c.bowMu.Unlock()
		c.updateAppearance(func(a *player.Appearance) { a.Eating = false })
		return
	}
	var inHand protocol.ItemStack
	c.player.Inventory(func(inv *player.Inventory) {
		inHand = inv.Slots[rules.SlotOfHand(inv, c.bow.hand)]
	})
	if inHand.ItemID != c.bow.item {
		c.bow = bowSession{}
		c.bowMu.Unlock()
		c.updateAppearance(func(a *player.Appearance) { a.Eating = false })
		return
	}
	c.bow.ticks++
	hand, item, ticks := c.bow.hand, c.bow.item, c.bow.ticks
	defer func() {
		if isSpyglassItem(item) {
			c.usingItemAdvancements(inHand)
		}
	}()
	finished := c.bow.limit > 0 && ticks > c.bow.limit
	bundle := rules.IsBundle(item)
	if finished {
		c.bow = bowSession{}
	}
	c.bowMu.Unlock()
	if bundle {
		c.tickBundleUse(hand, ticks) // the last tick still drops
		if finished {
			c.updateAppearance(func(a *player.Appearance) { a.Eating = false })
		}
		return
	}
	if finished {
		c.updateAppearance(func(a *player.Appearance) { a.Eating = false })
		if isSpyglassItem(item) {
			c.playSpyglassSound(registry.SoundItemSpyglassStopUsing)
		}
		return
	}
	c.chargeCrossbow(hand, item, ticks)
}

func (c *client) cancelBow() {
	c.bowMu.Lock()
	if c.bow.ticks <= 0 {
		c.bowMu.Unlock()
		return
	}
	c.bow = bowSession{}
	c.bowMu.Unlock()
	c.updateAppearance(func(a *player.Appearance) { a.Eating = false })
}

func (c *client) releaseBow() {
	c.bowMu.Lock()
	if c.bow.ticks <= 0 {
		c.bowMu.Unlock()
		return
	}
	hand, item, ticks := c.bow.hand, c.bow.item, c.bow.ticks
	elapsed := ticks - 1 // vanilla's timeHeld; ticks starts at 1
	c.bow = bowSession{}
	c.bowMu.Unlock()
	held := c.heldItem(hand)
	var spinStrength float64
	var tridentRelease bool
	if held.ItemID == item && registry.Item(held.ItemID) == registry.ItemTrident {
		spinStrength, tridentRelease = c.prepareTridentRelease(held, elapsed)
		if tridentRelease && spinStrength == 0 && c.player.GameMode() != protocol.GameModeCreative {
			c.spendUse()
		}
	}
	c.updateAppearance(func(a *player.Appearance) { a.Eating = false })
	if held.ItemID != item {
		return
	}
	if isSpyglassItem(held.ItemID) {
		c.playSpyglassSound(registry.SoundItemSpyglassStopUsing)
		c.startUseCooldown(held)
		return
	}
	if rules.IsBundle(held.ItemID) {
		return // the drops already happened
	}
	if isCrossbow(held) {
		if elapsed >= rules.CrossbowChargeTicks(held, &rules.EnchContext{Rand: c.ownDice()}) && len(held.ChargedProjectiles()) > 0 {
			c.startUseCooldown(held)
		}
		return // the charge fires nothing; the next use does
	}
	if registry.Item(held.ItemID) == registry.ItemTrident {
		if tridentRelease {
			c.releaseTrident(hand, held, spinStrength)
		}
		return
	}
	if registry.Item(held.ItemID) != registry.ItemBow {
		return // a goat horn's release does nothing
	}
	power := rules.BowPower(int(elapsed))
	if power < bowMinPower {
		return
	}
	creative := c.player.GameMode() == protocol.GameModeCreative
	ammo := c.findArrow()
	if !creative && !ammo.ok {
		return
	}

	pos := c.player.Position()
	ammoUse := int32(0) // infinite materials spend nothing
	if !creative {
		ammoUse = rules.ProcessAmmoUse(held, ammo.stack)
	}
	fired := ammoUse <= ammo.stack.Count
	if fired {
		var consume, ok bool
		power, consume, ok = c.shootBowAllowed(held, power, ammoUse != 0)
		if !ok {
			return
		}
		if consume && ammo.ok && !c.consumeAmmo(ammo, max(1, ammoUse)) {
			return
		}
		pickup := entity.PickupAllowed
		if creative || !consume {
			pickup = entity.PickupCreativeOnly
		}
		c.spawnBowArrow(pos, held, ammo.stack, power, pickup)
	}

	c.srv.broadcastSoundID(c.theWorld(), registry.SoundEntityArrowShoot, protocol.SoundCategoryPlayer,
		pos.X, pos.Y, pos.Z, 1.0,
		float32(1.0/(c.srv.levelRng.Float64()*0.4+1.2)+power*0.5))
	c.awardItemStat(registry.StatTypeUsed, held.ItemID, 1)
	if fired {
		c.wearHeld(hand, 1) // vanilla: ProjectileWeaponItem.getDurabilityUse
	}
	c.startUseCooldown(held)
}

func (c *client) spawnBowArrow(pos player.Position, bow, ammo protocol.ItemStack, power float64, pickup entity.ArrowPickup) {
	aimX, aimY, aimZ := entity.LookVector(pos.Yaw, pos.Pitch)
	vx, vy, vz := entity.ShootVelocity(aimX, aimY, aimZ, power*3.0, 1.0, c.srv.levelRng)
	yaw, pitch := entity.ArrowAngles(vx, vy, vz)
	movement := c.player.KnownMovement()
	vx += movement.X
	vz += movement.Z
	if !pos.OnGround {
		vy += movement.Y
	}
	c.srv.spawnArrowFrom(c.theWorld(),
		pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight-entity.ArrowSpawnBelow, pos.Z,
		vx, vy, vz, yaw, pitch,
		power == 1.0, entity.ArrowBaseDamage,
		pickup,
		c.player.EntityID, c.player.UUID, bow, 0, ammo)
}

func (c *client) consumeAmmo(ammo bowFind, count int32) bool {
	var payload []byte
	var visible bool
	c.player.Inventory(func(inv *player.Inventory) {
		stack := inv.Slots[ammo.slot]
		if stack.Count < count || !stack.Same(ammo.stack) {
			return
		}
		stack.Count -= count
		if stack.Empty() {
			stack = protocol.ItemStack{}
		}
		inv.Set(ammo.slot, stack)
		payload = inv.WindowSlot(playerWindowID, int32(ammo.slot), stack)
		visible = player.VisibleSlot(inv, ammo.slot)
	})
	if payload == nil {
		return false
	}
	c.send(protocol.IDPlayContainerSlot, payload)
	if visible {
		c.broadcastEquipment()
	}
	return true
}
