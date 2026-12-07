package server

import (
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

type useOnClick struct {
	hand, x, y, z int32
	ctx           rules.PlacementContext
}

type useOnResult uint8

const (
	useOnPass useOnResult = iota
	useOnRejected
	useOnConsumed
)

func useOnIf(used bool, err error) (useOnResult, error) {
	if used {
		return useOnConsumed, err
	}
	return useOnPass, err
}

// The matcher must include every stack the handler can use.
type itemUseOn struct {
	matches func(protocol.ItemStack) bool
	use     func(c *client, u useOnClick) (useOnResult, error)
}

// Keep overlapping handlers in vanilla dispatch order.
var itemUsesOn = []itemUseOn{
	{itemIs(registry.ItemLead), func(c *client, u useOnClick) (useOnResult, error) {
		handled, err := c.useLeadOnFence(u.hand, u.x, u.y, u.z)
		if handled && err == nil {
			c.awardUsedHeld(u.hand)
		}
		return useOnIf(handled, err)
	}},
	{itemIs(registry.ItemDebugStick), func(c *client, u useOnClick) (useOnResult, error) {
		if !c.debugStick(u.hand, u.x, u.y, u.z, true) {
			return useOnRejected, nil
		}
		c.awardUsedHeld(u.hand)
		return useOnConsumed, nil
	}},
	{func(s protocol.ItemStack) bool {
		_, egg := registry.SpawnEggEntity(registry.Item(s.ItemID))
		return egg
	}, func(c *client, u useOnClick) (useOnResult, error) {
		return c.useSpawnEgg(u.hand, u.x, u.y, u.z, u.ctx.Face), nil
	}},
	{itemIs(registry.ItemFlintAndSteel), func(c *client, u useOnClick) (useOnResult, error) {
		return c.useFlintAndSteel(u.hand, u.x, u.y, u.z, u.ctx.Face), nil
	}},
	{itemIs(registry.ItemFireCharge), func(c *client, u useOnClick) (useOnResult, error) {
		return c.useFireCharge(u.hand, u.x, u.y, u.z, u.ctx.Face), nil
	}},
	{itemIs(registry.ItemEnderEye), func(c *client, u useOnClick) (useOnResult, error) {
		return useOnIf(c.useEnderEye(u.hand, u.x, u.y, u.z))
	}},
	{itemIs(registry.ItemBrush), func(c *client, u useOnClick) (useOnResult, error) {
		c.useSwing = swingNone
		return useOnIf(c.useBrush(u.hand), nil)
	}},
	{itemIs(registry.ItemHoneycomb, registry.ItemShears), func(c *client, u useOnClick) (useOnResult, error) {
		return useOnIf(c.useTool(u.hand, u.x, u.y, u.z), nil)
	}},
	{itemIs(registry.ItemBoneMeal), func(c *client, u useOnClick) (useOnResult, error) {
		return useOnIf(c.useBoneMeal(u.hand, u.x, u.y, u.z, u.ctx.Face))
	}},
	{itemIs(registry.ItemPotion, registry.ItemSplashPotion, registry.ItemLingeringPotion),
		func(c *client, u useOnClick) (useOnResult, error) {
			return useOnIf(c.useWaterBottleOnMud(u.hand, u.x, u.y, u.z, u.ctx.Face), nil)
		}},
	{itemIs(registry.ItemPainting), func(c *client, u useOnClick) (useOnResult, error) {
		return c.placePainting(u.hand, u.x, u.y, u.z, u.ctx.Face)
	}},
	{itemIs(registry.ItemItemFrame, registry.ItemGlowItemFrame), func(c *client, u useOnClick) (useOnResult, error) {
		return c.placeItemFrame(u.hand, u.x, u.y, u.z, u.ctx.Face)
	}},
	{itemIs(registry.ItemArmorStand), func(c *client, u useOnClick) (useOnResult, error) {
		return c.placeArmorStand(u.hand, u.x, u.y, u.z, u.ctx.Face)
	}},
	{isCushionItem, func(c *client, u useOnClick) (useOnResult, error) {
		return c.placeCushion(u.hand, u.x, u.y, u.z, u.ctx)
	}},
	{itemIs(registry.ItemEndCrystal), func(c *client, u useOnClick) (useOnResult, error) {
		return c.placeEndCrystal(u.hand, u.x, u.y, u.z)
	}},
	{itemIs(registry.ItemFireworkRocket), func(c *client, u useOnClick) (useOnResult, error) {
		return c.launchFireworkOnFace(u.hand, u.x, u.y, u.z, u.ctx.Face,
			u.ctx.CursorX, u.ctx.CursorY, u.ctx.CursorZ)
	}},
	{itemIs(registry.ItemMinecart, registry.ItemChestMinecart, registry.ItemFurnaceMinecart,
		registry.ItemTntMinecart, registry.ItemHopperMinecart, registry.ItemCommandBlockMinecart), func(c *client, u useOnClick) (useOnResult, error) {
		return c.placeMinecart(u.hand, u.x, u.y, u.z)
	}},
	{itemIs(registry.ItemCompass), func(c *client, u useOnClick) (useOnResult, error) {
		return useOnIf(c.lockLodestone(u.hand, u.x, u.y, u.z))
	}},
	{func(s protocol.ItemStack) bool { return registry.Item(s.ItemID).IsMap() }, func(c *client, u useOnClick) (useOnResult, error) {
		return c.toggleMapBanner(u.hand, u.x, u.y, u.z), nil
	}},
	blockTransformerUseOn,
	{func(s protocol.ItemStack) bool { return rules.PlacesOnWater(registry.Item(s.ItemID)) }, func(*client, useOnClick) (useOnResult, error) {
		return useOnRejected, nil
	}},
}

func (c *client) useHeldItemOn(u useOnClick, held protocol.ItemStack) (used bool, err error) {
	for _, entry := range itemUsesOn {
		if !entry.matches(held) {
			continue
		}
		c.useSwing = swingPredicted
		result, err := entry.use(c, u)
		if result == useOnConsumed {
			return err == nil, err
		}
		c.useSwing = swingNone
		if result == useOnRejected || err != nil {
			return false, err
		}
	}
	item := registry.Item(held.ItemID)
	block, ok := item.Block()
	if !ok {
		return false, nil
	}
	used, err = c.placeHeldBlock(u, held, block)
	if err != nil {
		return used, err
	}
	if !used {
		c.useSwing = swingPredicted
		used, err = c.useBlockTransformer(u.hand, u.x, u.y, u.z, u.ctx.Face)
		if !used && err == nil {
			c.useSwing = swingNone
			used = c.useBlockConsumable(u.hand, held)
		}
	}
	if used && err == nil && item == registry.ItemPowderSnowBucket && c.player.GameMode() != protocol.GameModeCreative {
		c.itemUse.container = &protocol.ItemStack{ItemID: int32(registry.ItemBucket), Count: 1}
		if held.Count <= 1 {
			c.blockUseTool = stackConsumed
		}
	}
	return used, err
}

func itemIs(items ...registry.Item) func(protocol.ItemStack) bool {
	return func(s protocol.ItemStack) bool { return slices.Contains(items, registry.Item(s.ItemID)) }
}

var ownsUseOn = func() []bool {
	items := make([]bool, registry.ItemCount)
	for _, item := range []registry.Item{
		registry.ItemBoneMeal, registry.ItemFlintAndSteel, registry.ItemFireCharge,
		registry.ItemEnderEye, registry.ItemLead, registry.ItemDebugStick, registry.ItemBrush,
		registry.ItemHoneycomb, registry.ItemPotion, registry.ItemSplashPotion, registry.ItemLingeringPotion,
		registry.ItemPainting, registry.ItemItemFrame, registry.ItemGlowItemFrame,
		registry.ItemArmorStand, registry.ItemEndCrystal, registry.ItemFireworkRocket,
		registry.ItemMinecart, registry.ItemChestMinecart, registry.ItemFurnaceMinecart,
		registry.ItemTntMinecart, registry.ItemHopperMinecart, registry.ItemCommandBlockMinecart,
	} {
		items[item] = true
	}
	for item := range registry.Item(registry.ItemCount) {
		_, egg := registry.SpawnEggEntity(item)
		_, cushion := cushionColorOfItem(item)
		items[item] = items[item] || egg || cushion
	}
	return items
}()

var blockTransformerUseOn = itemUseOn{
	matches: func(s protocol.ItemStack) bool {
		item := registry.Item(s.ItemID)
		if item < 0 || int(item) >= len(ownsUseOn) || ownsUseOn[item] {
			return false
		}
		if _, block := item.Block(); block {
			return false
		}
		_, ok := registry.StackBlockTransformer(s)
		return ok
	},
	use: func(c *client, u useOnClick) (useOnResult, error) {
		return useOnIf(c.useBlockTransformer(u.hand, u.x, u.y, u.z, u.ctx.Face))
	},
}
