package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/inventory"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

func (c *client) sendEnchantProperties(view windowView, props [protocol.EnchantPropertyCount]int32) error {
	for i, value := range props {
		if err := c.sendContainerProperty(view, int32(i), value); err != nil {
			return err
		}
	}
	if view.w != nil {
		view.w.SentProps = props
	}
	return nil
}

// The caller holds the inventory lock.
func (c *client) recomputeEnchantOffers(view windowView) {
	shelves := rules.CountBookshelves(c.theWorld(), view.w.x, view.w.y, view.w.z)
	view.w.Props = inventory.EnchantProps(c.xpSeed.Load(), shelves, view.w.Menu[0])
}

func (c *client) updateEnchantOffers(view windowView) error {
	if view.w == nil || view.w.virtual {
		return nil
	}
	listening := c.enchantListening(pluginruntime.PrepareEnchant)
	if listening {
		c.pluginPrepareEnchant(view)
	}
	var err error
	c.player.Inventory(func(inv *player.Inventory) {
		if !listening {
			c.recomputeEnchantOffers(view)
		}
		for i, value := range view.w.Props {
			if value == view.w.SentProps[i] {
				continue
			}
			if err = c.sendContainerProperty(view, int32(i), value); err != nil {
				return
			}
		}
		view.w.SentProps = view.w.Props
	})
	return err
}

// Read mode and level before taking the inventory lock.
func (c *client) handleContainerButtonClick(r *protocol.Reader) error {
	windowID := r.ReadVarInt()
	button := r.ReadVarInt()
	if err := r.Err(); err != nil {
		return c.decodeFailure("container_button_click", err)
	}
	if c.player.GameMode() == protocol.GameModeSpectator {
		return nil
	}
	view := c.currentView()
	if windowID != view.id || (view.kind != windowLectern &&
		view.kind != windowEnchant && view.kind != windowStonecutter && view.kind != windowLoom) {
		c.log.Debug("ignoring a button click on a window that has no buttons",
			"window", windowID, "button", button)
		return nil
	}
	if view.w == nil || !c.containerStillOpen(view.w) {
		c.log.Debug("ignoring a button click on a window out of reach", "window", windowID)
		return nil
	}
	if view.kind == windowLectern {
		return c.handleLecternButton(view, button)
	}
	if view.kind == windowLoom {
		return c.handleLoomButton(view, button)
	}
	if view.kind == windowStonecutter {
		return c.handleStonecutterButton(view, button)
	}
	if button < 0 || button > 2 {
		c.log.Debug("ignoring a button click outside the table's offers", "button", button)
		return nil
	}

	creative := c.player.GameMode() == protocol.GameModeCreative
	level := int32(c.player.Vitals().ExperienceLevel)

	var enchanted, lapis protocol.ItemStack
	var plan inventory.EnchantPlan
	var applied bool
	c.player.Inventory(func(inv *player.Inventory) {
		w := view.w
		costs := [3]int32(w.Props[:3])
		plan, applied = inventory.PlanEnchant(w.Menu[:], button, c.xpSeed.Load(), costs, level, creative)
	})
	if applied && c.enchantListening(pluginruntime.EnchantItem) {
		plan, applied = c.pluginEnchantPress(view, plan, button, level, creative)
		if !applied {
			c.player.Inventory(func(inv *player.Inventory) {
				_ = c.sendContainerSlot(inv, view, 0, view.w.Menu[0])
				_ = c.sendContainerSlot(inv, view, 1, view.w.Menu[1])
			})
		}
	}
	if !applied {
		return nil
	}
	cost := plan.Cost
	c.player.Inventory(func(inv *player.Inventory) {
		w := view.w
		applied = inventory.ApplyEnchant(w.Menu[:], plan, creative)
		if !applied {
			return
		}
		c.xpSeed.Store(int32(c.srv.levelRng.Uint32()))
		enchanted, lapis = w.Menu[0], w.Menu[1]
	})
	if !applied {
		return nil
	}
	c.awardStat(player.Custom(registry.CustomStatEnchantItem), 1)
	c.enchantedItemAdvancements(enchanted, plan.Cost)

	var sendErr error
	c.player.Inventory(func(inv *player.Inventory) {
		if err := c.sendContainerSlot(inv, view, 0, enchanted); err != nil {
			sendErr = err
			return
		}
		sendErr = c.sendContainerSlot(inv, view, 1, lapis)
	})
	if sendErr != nil {
		return sendErr
	}
	if err := c.updateEnchantOffers(view); err != nil {
		return err
	}
	// The click sends the level bar immediately. Vanilla sends it the next tick.
	var levelErr error
	c.player.UpdateVitals(func(v *player.Vitals) {
		rules.GiveExperienceLevels(v, -int(cost))
	})
	levelErr = c.sendExperience()
	if levelErr != nil {
		return levelErr
	}

	// The click queues the sound after its writes. Vanilla plays it before the slot updates.
	sound := soundEffectIDAt(registry.SoundBlockEnchantmentTableUse,
		protocol.SoundCategoryBlock,
		float64(view.w.x)+0.5, float64(view.w.y)+0.5, float64(view.w.z)+0.5,
		1.0, 0.9+0.1*c.srv.soundRng.Float32())
	c.srv.broadcastSoundPacketExcept(view.w.w, c, sound)
	c.sendIn(view.w.w, protocol.IDPlaySoundEffect, sound)
	return nil
}
