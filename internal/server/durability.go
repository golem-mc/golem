package server

import (
	mrand "math/rand"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

func (c *client) ownDice() *mrand.Rand {
	c.ownMu.Lock()
	defer c.ownMu.Unlock()
	if c.ownRng == nil {
		c.ownRng = newDice(c.srv.seedFor("player", int64(c.player.EntityID)))
	}
	return c.ownRng
}

// The caller holds the inventory lock.
func (c *client) setSlotUnder(inv *player.Inventory, slot int, stack protocol.ItemStack) (payload []byte, visible bool) {
	inv.Set(slot, stack)
	return inv.WindowSlot(playerWindowID, int32(slot), stack), player.VisibleSlot(inv, slot)
}

type slotWear struct {
	payload        []byte
	slot           int
	visible, broke bool
	item           int32

	before            protocol.ItemStack
	durability, delta int32
}

// The caller holds the inventory lock.
func (c *client) wearUnder(inv *player.Inventory, slot int, n int32) slotWear {
	worn, w := c.wearSlot(inv.Slots[slot], slot, n)
	if w.item != 0 {
		w.payload, w.visible = c.setSlotUnder(inv, slot, worn)
	}
	return w
}

func (c *client) wearSlot(was protocol.ItemStack, slot int, n int32) (protocol.ItemStack, slotWear) {
	worn, breaks := rules.Wear(was, n)
	if worn.Damage == was.Damage && worn.Count == was.Count {
		return was, slotWear{slot: slot}
	}
	if breaks {
		c.awardItemStat(registry.StatTypeBroken, was.ItemID, 1)
	}
	return worn, slotWear{slot: slot, broke: breaks, item: was.ItemID,
		before: was, durability: registry.StackMaxDamage(was) - (was.Damage + n), delta: -n}
}

func (c *client) tellWear(w slotWear) {
	if w.payload == nil {
		return
	}
	if w.item != 0 {
		c.woreItemAdvancements(w.before, w.durability, w.delta)
	}
	if w.broke {
		if status, ok := rules.BreakStatus(w.slot); ok {
			c.srv.broadcastWorld(c.theWorld(), protocol.IDPlayEntityEvent,
				entityEventPayload(c.player.EntityID, status))
		}
		c.log.Debug("item broke", "slot", w.slot)
		c.pluginItemBreak(w.item)
	}
	c.send(protocol.IDPlayContainerSlot, w.payload)
	if w.visible {
		c.broadcastEquipment()
	}
}

func (c *client) wearHeld(hand int32, n int32) {
	c.wearHeldWith(hand, n, rules.ProcessDurabilityChange)
}

func (c *client) wearHeldWith(hand int32, n int32, process func(protocol.ItemStack, int32, *mrand.Rand) int32) {
	if n <= 0 || c.player.GameMode() == protocol.GameModeCreative {
		return
	}
	if n = c.pluginItemDamageHeld(hand, n); n <= 0 {
		return
	}
	var w slotWear
	c.player.Inventory(func(inv *player.Inventory) {
		slot := rules.SlotOfHand(inv, hand)
		w = c.wearUnder(inv, slot, process(inv.Slots[slot], n, c.ownDice()))
	})
	c.tellWear(w)
}

func (c *client) wearAttackWeapon(n int32) {
	if n <= 0 || c.player.GameMode() == protocol.GameModeCreative {
		return
	}
	if !c.player.Appearance().SpinAttack {
		c.wearHeld(protocol.HandMain, n)
		return
	}
	c.spinMu.Lock()
	weapon := c.spin.weapon
	c.spinMu.Unlock()
	identity := weapon.StackIdentity()
	if n = c.pluginItemDamage(weapon, n); n <= 0 {
		return
	}

	var w slotWear
	c.player.Inventory(func(inv *player.Inventory) {
		slot := -1
		for index, stack := range inv.Slots {
			if stack.StackIdentity() == identity {
				slot = index
				break
			}
		}
		if slot < 0 {
			return
		}
		w = c.wearUnder(inv, slot, rules.ProcessDurabilityChange(inv.Slots[slot], n, c.ownDice()))
	})
	c.tellWear(w)
}

func (c *client) hurtHelmet(damage float64, damageType registry.DamageType) bool {
	var w slotWear
	var worn bool
	n := rules.ArmourWearPerPiece(damage)
	spared := func(stack protocol.ItemStack) bool { return registry.StackSparedHurtWear(stack, damageType) }
	if asked := c.askWear(n, spared, player.ArmorSlot); asked != nil {
		n = asked[0]
	}
	c.player.Inventory(func(inv *player.Inventory) {
		stack := inv.Slots[player.ArmorSlot]
		worn = !stack.Empty()
		if worn && !spared(stack) {
			w = c.wearUnder(inv, player.ArmorSlot, rules.ProcessDurabilityChange(stack, n, c.ownDice()))
		}
	})
	c.tellWear(w)
	return worn
}
