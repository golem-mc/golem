package rules

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func GrindstoneCombine(input, additional protocol.ItemStack) protocol.ItemStack {
	switch {
	case input.Empty() && additional.Empty():
		return protocol.ItemStack{}
	case input.Count > 1 || additional.Count > 1:
		return protocol.ItemStack{}
	case input.Empty() || additional.Empty():
		lone := additional
		if !input.Empty() {
			lone = input
		}
		if len(lone.Enchantments) == 0 && len(lone.StoredEnchantments) == 0 {

			return protocol.ItemStack{}
		}

		lone.Enchantments = cloneEnchantments(lone.Enchantments)
		lone.StoredEnchantments = cloneEnchantments(lone.StoredEnchantments)
		return grindstoneStripped(lone)
	}
	if input.ItemID != additional.ItemID {

		return protocol.ItemStack{}
	}
	return grindstoneMerge(input, additional)
}

func grindstoneStripped(copy protocol.ItemStack) protocol.ItemStack {
	kept := Disenchant(&copy)
	if isEnchantedBook(copy) && kept == 0 {
		copy.ItemID = int32(registry.ItemBook)
	}
	cost := int32(0)
	for range kept {
		cost = IncreasedRepairCost(cost)
	}

	copy.SetRepairCost(cost)
	return copy
}

func grindstoneMerge(input, additional protocol.ItemStack) protocol.ItemStack {
	count := int32(1)
	damageable := registry.StackDamageable(input)
	if !damageable {
		if registry.StackMaxStackSize(input) < 2 || !input.Equal(additional) {
			return protocol.ItemStack{}
		}
		count = 2
	}
	merged := input
	merged.Count = count

	merged.Enchantments = cloneEnchantments(input.Enchantments)
	merged.StoredEnchantments = cloneEnchantments(input.StoredEnchantments)
	if damageable {
		inputMax, additionalMax := registry.StackMaxDamage(input), registry.StackMaxDamage(additional)
		maxDamage := max(inputMax, additionalMax)
		inputRemaining := inputMax - registry.ClampDamage(input.Damage, inputMax)
		additionalRemaining := additionalMax - registry.ClampDamage(additional.Damage, additionalMax)
		remaining := inputRemaining + additionalRemaining + maxDamage*5/100
		registry.SetStackMaxDamage(&merged, maxDamage)
		merged.SetDamage(max(maxDamage-remaining, 0))
	}
	grindstoneMergeCurses(&merged, additional)
	return grindstoneStripped(merged)
}

func grindstoneMergeCurses(item *protocol.ItemStack, additional protocol.ItemStack) {
	component := enchantmentComponent(item)
	own := *component
	extra := anvilEnchantmentsOf(additional)
	for id, level := range extra {
		if level <= 0 {
			continue
		}
		if level > 255 {
			level = 255
		}
		if registry.EnchantmentInTag(id, "minecraft:curse") && own[id] != 0 {
			continue
		}
		if own == nil {
			own = make(map[int32]int32, len(extra))
		}
		if level > own[id] {
			own[id] = level
		}
	}
	item.SetEnchantments(isEnchantedBook(*item), own)
}

func GrindstoneWorth(stack protocol.ItemStack) int {
	worth := 0
	for id, level := range anvilEnchantmentsOf(stack) {
		def, ok := registry.EnchantmentEffectsByID(id)
		if !ok || level <= 0 || registry.EnchantmentInTag(id, "minecraft:curse") {
			continue
		}
		worth += int(def.MinCost(level))
	}
	return worth
}

func GrindstoneAward(worth int, roll float64) int {
	if worth <= 0 {
		return 0
	}
	half := (worth + 1) / 2
	return half + int(roll*float64(half))
}
