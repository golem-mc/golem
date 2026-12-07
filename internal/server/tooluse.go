package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func (c *client) useTool(hand, x, y, z int32) bool {
	held := c.heldItem(hand)
	if held.Empty() {
		return false
	}
	var use rules.ToolUse
	var ok bool
	switch registry.Item(held.ItemID) {
	case registry.ItemHoneycomb:
		use, ok = rules.HoneycombWax(c.theWorld().BlockAt(x, y, z))
	case registry.ItemShears:
		use, ok = rules.ShearsTrim(c.theWorld().BlockAt(x, y, z))
	}
	if !ok {
		return false
	}
	c.applyToolUse(hand, x, y, z, held, use, "")
	return true
}

func (c *client) useBlockTransformer(hand, x, y, z, face int32) (bool, error) {
	held := c.heldItem(hand)
	transformer, present := registry.StackBlockTransformer(held)
	if !present {
		return false, nil
	}
	if transformer == registry.BlockTransformerHoe {
		return c.useHoe(hand, x, y, z, face)
	}
	w := c.theWorld()
	var use rules.ToolUse
	var ok bool
	heldBack := rules.TransformHeldBackByShield(hand, c.heldItem(protocol.HandOff), c.player.Appearance().Sneaking)
	switch transformer {
	case registry.BlockTransformerAxe:
		if heldBack {
			return false, nil
		}
		use, ok = rules.AxeConversion(w.BlockAt(x, y, z))
	case registry.BlockTransformerShovel:
		use, ok = rules.ShovelConversion(w, x, y, z, face, heldBack)
	}
	if !ok {
		return false, nil
	}
	c.applyToolUse(hand, x, y, z, held, use, transformer)
	c.itemUsedOn = true
	return true, nil
}

func (c *client) applyToolUse(hand, x, y, z int32, held protocol.ItemStack, use rules.ToolUse, transformer registry.BlockTransformer) {
	w := c.theWorld()
	c.itemUsedOnBlockAdvancements(w, x, y, z, held)
	if use.Sound != registry.SoundNone {
		c.srv.broadcastSoundIDExcept(w, c,
			use.Sound, protocol.SoundCategoryBlock, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0)

	}
	if use.LevelEvent != 0 {
		c.srv.broadcastLevelEventExcept(w, c, use.LevelEvent, x, y, z, 0)
		if use.HasPartner {
			c.srv.broadcastLevelEventExcept(w, c, use.LevelEvent, x+use.PartnerDX, y, z+use.PartnerDZ, 0)
		}
	}
	c.setUsedBlock(w, x, y, z, use.State)
	c.gameEventAt(rules.GameEventBlockChange, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, use.State)
	if use.HasPartner {
		px, pz := x+use.PartnerDX, z+use.PartnerDZ
		c.gameEventAt(rules.GameEventBlockChange, float64(px)+0.5, float64(y)+0.5, float64(pz)+0.5, w.BlockAt(px, y, pz))
	}
	c.awardUsedHeld(hand)
	if c.player.GameMode() != protocol.GameModeCreative {
		if use.Consumes {
			_ = c.consumeHeld(hand)
		} else if transformer != "" {
			c.spendBlockTransform(hand, held)
		} else {
			c.wearHeld(hand, 1)
		}
	}
}

func (c *client) spendBlockTransform(hand int32, held protocol.ItemStack) {
	if c.player.GameMode() == protocol.GameModeCreative {
		return
	}
	if registry.StackMaxStackSize(held) > 1 &&
		(registry.StackMaxDamage(held) == 0 || held.Unbreakable || held.Damage == 0) {
		_ = c.consumeHeld(hand)
	} else {
		c.wearHeld(hand, 1)
	}
}

func (c *client) useItemOnBlock(hand, x, y, z int32, ctx rules.PlacementContext) (use rules.BlockUseKind) {
	c.useSwing = swingPredicted
	defer func() {
		if use == rules.BlockUsePass {
			c.useSwing = swingNone
		}
	}()
	switch {
	case c.carvePumpkin(hand, x, y, z, ctx):
		return rules.BlockUseItem
	case c.harvestBerries(hand, x, y, z):
		return rules.BlockUseDefault
	case c.useSignApplicator(hand, x, y, z):
		return rules.BlockUseItem
	}
	if use := c.useCakeOrCandle(hand, x, y, z, ctx); use != rules.BlockUsePass {
		return use
	}
	if use := c.useFlowerPot(hand, x, y, z); use != rules.BlockUsePass {
		return use
	}
	if use := c.useComposter(hand, x, y, z); use != rules.BlockUsePass {
		return use
	}
	if c.useCauldron(hand, x, y, z) ||
		c.useRespawnAnchorCharge(hand, x, y, z) ||
		c.useJukebox(hand, x, y, z) || c.useLectern(hand, x, y, z) || c.useChiseledBookshelf(hand, x, y, z, ctx) ||
		c.useShelf(hand, x, y, z, ctx) || c.useCampfire(hand, x, y, z) ||
		c.useBeehive(hand, x, y, z) || c.useDecoratedPot(hand, x, y, z) ||
		c.useVault(hand, x, y, z) || c.useCopperGolemStatue(hand, x, y, z) ||
		c.useRedstoneOre(hand, x, y, z) || c.useTNT(hand, x, y, z) {
		return rules.BlockUseItem
	}
	return rules.BlockUsePass
}

func (c *client) harvestBerries(hand, x, y, z int32) bool {
	if hand != protocol.HandMain {
		return false
	}
	w := c.theWorld()
	orig := w.BlockAt(x, y, z)
	pick, ok := rules.BerryHarvest(orig, c.heldItem(hand).ItemID == int32(registry.ItemBoneMeal))
	if !ok {
		return false
	}
	loot := c.srv.blockInteractLootContext(w, x, y, z, orig, protocol.ItemStack{}, c.LootEntity())
	for _, stack := range rules.RollLoot(pick.Table, &loot, c.srv.lootRng) {
		c.srv.spawnBlockDrop(w, x, y, z, stack)
	}
	c.srv.broadcastSoundID(w,
		pick.Sound, protocol.SoundCategoryBlock, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 0.8+c.srv.soundRng.Float32()*0.4)

	c.srv.writeBlock(w, x, y, z, pick.After, nil, writeLight|writeLightAfter|writeNeighborShapes)
	c.gameEventAt(rules.GameEventBlockChange, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, pick.After)
	return true
}

func (c *client) carvePumpkin(hand, x, y, z int32, ctx rules.PlacementContext) bool {
	held := c.heldItem(hand)
	w := c.theWorld()
	orig := w.BlockAt(x, y, z)
	if held.Empty() || held.ItemID != int32(registry.ItemShears) || registry.BlockOf(orig) != registry.BlockPumpkin {
		return false
	}
	if ctx.Face < 0 || int(ctx.Face) >= len(protocol.FaceOffset) {
		return false
	}
	state, dx, dz := rules.PumpkinCarve(ctx.Face, ctx.Yaw)
	loot := c.srv.blockInteractLootContext(w, x, y, z, orig, held, c.LootEntity())
	for _, stack := range rules.RollLoot("minecraft:carve/pumpkin", &loot, c.srv.lootRng) {
		c.srv.spawnItem(w, stack,
			float64(x)+0.5+float64(dx)*0.65, float64(y)+0.1, float64(z)+0.5+float64(dz)*0.65,
			0.05*float64(dx)+c.srv.popRng.Float64()*0.02, 0.05, 0.05*float64(dz)+c.srv.popRng.Float64()*0.02, 0)
	}
	c.srv.broadcastSoundID(w,
		registry.SoundBlockPumpkinCarve, protocol.SoundCategoryBlock, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0)

	c.gameEventAtCell(rules.GameEventShear, x, y, z)
	c.setUsedBlock(w, x, y, z, state)
	c.awardUsedHeld(hand)
	c.wearHeld(hand, 1)
	return true
}

func (c *client) setUsedBlock(w *world.World, x, y, z int32, state uint16) {
	c.srv.writeBlock(w, x, y, z, state, nil, writeLight|writeLightAfter|writeWake)
}
