package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

func (c *client) holdsDebugStick(hand int32) bool {
	held := c.heldItem(hand)
	if held.Empty() {
		return false
	}
	return registry.Item(held.ItemID) == registry.ItemDebugStick
}

func (c *client) debugStick(hand, x, y, z int32, cycle bool) bool {
	if !c.canUseGameMasterBlocks() {
		return false
	}
	w := c.theWorld()
	state := w.BlockAt(x, y, z)
	name := blockNameOfState(state)
	held := c.heldItem(hand)
	selected := held.DebugStick[name]
	backward := c.player.Appearance().Sneaking
	if len(registry.BlockPropertyNames(name)) == 0 {
		c.sendDebugStickLine("item.minecraft.debug_stick.empty", name)
		return false
	}
	if held.Removes(protocol.DataComponentDebugStickState) {
		return false
	}
	if cycle {
		newState, prop, value, ok := rules.DebugStickCycle(state, selected, backward)
		if !ok {
			return false
		}
		if w.SetBlock(x, y, z, newState) {
			c.srv.markChanged(w, x, y, z)
		}
		c.sendDebugStickLine("item.minecraft.debug_stick.update", prop, value)
		return true
	}
	prop, value, ok := rules.DebugStickSelect(state, selected, backward)
	if !ok {
		return false
	}
	c.player.Inventory(func(inv *player.Inventory) {
		slot := rules.SlotOfHand(inv, hand)
		stack := inv.Slots[slot]
		stack.SetDebugStickProperty(name, prop)
		inv.Set(slot, stack)
	})
	c.sendDebugStickLine("item.minecraft.debug_stick.select", prop, value)
	return true
}

func (c *client) sendDebugStickLine(key string, args ...string) {
	with := make([]protocol.Text, len(args))
	for i, a := range args {
		with[i] = protocol.Text{Text: a}
	}
	c.send(protocol.IDPlaySystemChat, systemChatPayload(protocol.Text{Translate: key, With: with}, true))
}
