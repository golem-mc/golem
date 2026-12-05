package rules

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

const FishingLootTable = "minecraft:gameplay/fishing"

func FishingLuck(rod protocol.ItemStack, ctx ...*EnchContext) int {
	value := itemEnchValue(rod, ctx, func(e *registry.EnchantmentEffects) []registry.EnchConditional { return e.FishingLuckBonus }, 0)
	return max(0, int(value))
}

func FishingLureTicks(rod protocol.ItemStack, ctx ...*EnchContext) int {
	value := itemEnchValue(rod, ctx, func(e *registry.EnchantmentEffects) []registry.EnchConditional { return e.FishingTimeReduction }, 0)
	return int(float32(max(0, value)) * 20)
}
