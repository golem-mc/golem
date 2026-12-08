package server

import (
	"errors"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const dropSpamThreshold = 1480

func (c *client) handleCreativeSlot(r *protocol.Reader) error {
	slot := int32(r.ReadI16())
	stack, ok := r.ReadUntrustedSlot()
	if err := r.Err(); err != nil {
		// Excess nesting disconnects with the packet name. Vanilla's decoder overflows its stack.
		if errors.Is(err, protocol.ErrSlotTooDeep) {
			return c.decodeFailure("set_creative_mode_slot", err)
		}
		return nil
	}

	if c.player.GameMode() != protocol.GameModeCreative {
		c.log.Debug("ignoring a creative inventory action outside creative mode", "slot", slot)
		return nil
	}
	if ok && !stack.Empty() {
		registry.DropRemovalsWithoutDefault(&stack)
		if _, known := registry.ItemName(stack.ItemID); !known || stack.ItemID == 0 {
			c.log.Debug("refused an unknown item", "slot", slot, "item", stack.ItemID)
			ok = false
		} else if stack.Count > registry.StackMaxStackSize(stack) {
			c.log.Debug("refused a stack larger than the item's maximum",
				"slot", slot, "item", stack.ItemID, "count", stack.Count)
			ok = false
		}
		if stack.Damage > 0 && !stack.Unbreakable && stack.Damage >= registry.StackMaxDamage(stack) {
			c.log.Debug("refused a stack with wear an item cannot take", "slot", slot, "item", stack.ItemID)
			ok = false
		}
	}

	if slot == -1 {
		if ok && !stack.Empty() {
			if !c.dropSpam.allow(c.spamTick(), dropSpamThreshold) {
				c.log.Warn("refused a creative drop past the drop throttle",
					"player", c.player.Name, "threshold", dropSpamThreshold)
				return nil
			}
			c.throwFromHand(stack, nil)
		}
		return nil
	}

	if slot < 1 || !player.ValidSlot(slot) {
		return nil
	}

	if !ok {
		var was []byte
		c.player.Inventory(func(inv *player.Inventory) {
			was = inv.WindowSlot(playerWindowID, slot, inv.Slots[slot])
		})
		c.log.Debug("refused an item the server cannot hold", "slot", slot)
		return c.writePacket(protocol.IDPlayContainerSlot, "set container slot", was)
	}

	var visible bool
	c.player.Inventory(func(inv *player.Inventory) {
		inv.Set(int(slot), stack)
		visible = slot >= player.ArmorSlot && slot < player.ArmorSlot+player.ArmorSlots ||
			slot == player.OffHandSlot ||
			slot == player.HotbarSlot+inv.Selected
	})
	if visible {
		c.broadcastEquipment()
	}
	return nil
}

func (c *client) syncTwoSlots(a, b int, msg string, args ...any) error {
	var slots [2][]byte
	c.player.Inventory(func(inv *player.Inventory) {
		slots[0] = inv.WindowSlot(playerWindowID, int32(a), inv.Slots[a])
		slots[1] = inv.WindowSlot(playerWindowID, int32(b), inv.Slots[b])
	})
	for _, packet := range slots {
		if err := c.writePacket(protocol.IDPlayContainerSlot, "set container slot", packet); err != nil {
			return err
		}
	}
	c.broadcastEquipment()
	c.log.Debug(msg, args...)
	return nil
}

func (c *client) equipHeldItem(hand int32, before protocol.ItemStack) (bool, error) {
	var held, worn int
	var equipped, instant bool
	var item int32
	var was, now, stow, extra protocol.ItemStack
	creative := c.player.GameMode() == protocol.GameModeCreative
	c.player.Inventory(func(inv *player.Inventory) {
		held = player.HotbarSlot + int(inv.Selected)
		if hand == protocol.HandOff {
			held = player.OffHandSlot
		}
		item = inv.Slots[held].ItemID
		if eq, ok := registry.StackEquippable(inv.Slots[held]); ok {
			if slot, ok := player.EquipmentSlotOf(eq.Slot); ok {
				was = inv.Slots[slot]
			}
		}
		worn, stow, equipped = inv.Equip(held, creative)
		if equipped {
			now = inv.Slots[worn]
			instant = rules.DefaultUseIsInstant(before)
			if !creative && instant {
				stack := inv.Slots[held]
				inv.Slots[held], extra = afterUseRemainder(before, stack.Count, stack)
			}
		}
	})
	if !equipped {
		return false, nil
	}
	c.armorChanged(worn, was, now)
	c.awardItemStat(registry.StatTypeUsed, item, 1)
	if err := c.syncTwoSlots(held, worn, "equipped held item", "from", held, "to", worn); err != nil {
		return true, err
	}
	if !stow.Empty() {
		if left := c.addToInventory(stow); left > 0 {
			stow.Count = left
			c.throwItem(stow)
		}
	}
	if !extra.Empty() {
		c.takeResult(extra)
	}
	if instant {
		c.startUseCooldown(before)
	}
	return true, nil
}

func (c *client) swapHands() error {
	newMain, newOff, ok, edited := c.pluginSwapHands()
	var main, off int
	c.player.Inventory(func(inv *player.Inventory) {
		if !ok {
			main, off = player.HotbarSlot+int(inv.Selected), player.OffHandSlot
			return
		}
		main, off = inv.SwapHands()
		if edited {
			inv.Set(main, newMain)
			inv.Set(off, newOff)
		}
	})
	return c.syncTwoSlots(main, off, "swapped hands", "main", main, "off", off)
}

func (c *client) pickBlock(pick protocol.ItemStack) error {
	var a, b, was, selected int
	var rewrote bool
	// Read mode before taking the inventory lock, which also takes the player lock.
	creative := c.player.GameMode() == protocol.GameModeCreative
	c.player.Inventory(func(inv *player.Inventory) {
		was = int(inv.Selected)
		a, b, rewrote = inv.PickStack(pick, creative)
		selected = int(inv.Selected)
	})
	if err := c.writePacket(protocol.IDPlayHeldItem, "set held item", player.HeldItem(int32(selected))); err != nil {
		return err
	}
	if !rewrote {
		if selected != was {
			c.broadcastEquipment()
		}
		return nil
	}
	if b < 0 {
		var payload []byte
		c.player.Inventory(func(inv *player.Inventory) {
			payload = inv.WindowSlot(playerWindowID, int32(a), inv.Slots[a])
		})
		if err := c.writePacket(protocol.IDPlayContainerSlot, "set container slot", payload); err != nil {
			return err
		}
		c.broadcastEquipment()
		return nil
	}
	return c.syncTwoSlots(a, b,
		"picked an item into the held slot", "held", a, "from", b)
}

func (c *client) sendHeldItem() error {
	var selected int32
	c.player.Inventory(func(inv *player.Inventory) { selected = inv.Selected })
	return c.writePacket(protocol.IDPlayHeldItem, "set held item", player.HeldItem(selected))
}
