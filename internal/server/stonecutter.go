package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/inventory"
	"github.com/golem-mc/golem/internal/server/player"
)

const StonecutterSelectedProperty = 0

func (c *client) handleStonecutterButton(view windowView, button int32) error {
	var result protocol.ItemStack
	picked := false
	c.player.Inventory(func(*player.Inventory) {
		if view.w != nil {
			result, picked = view.w.PickStonecutter(button)
		}
	})
	if !picked {
		return nil
	}
	var sendErr error
	c.player.Inventory(func(inv *player.Inventory) {
		sendErr = c.sendContainerSlot(inv, view, inventory.StonecutterResultSlot, result)
	})
	if sendErr != nil {
		return sendErr
	}
	return c.sendStonecutterSelected(view)
}

func (c *client) sendStonecutterSelected(view windowView) error {
	if view.kind != windowStonecutter || view.w == nil {
		return nil
	}
	selected, moved := view.w.StonecutterSelectionMoved()
	return c.sendWindowSelection(view, StonecutterSelectedProperty, selected, moved)
}
