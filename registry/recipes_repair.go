package registry

import "github.com/golem-mc/golem/internal/protocol"

const repairBonusPercent = 5

func repairItem(cells []protocol.ItemStack) (protocol.ItemStack, bool) {
	i, j, ok := gridPair(cells)
	if !ok {
		return protocol.ItemStack{}, false
	}
	first, second := cells[i], cells[j]
	firstMax, secondMax := StackMaxDamage(first), StackMaxDamage(second)
	if first.ItemID != second.ItemID || first.Count != 1 || second.Count != 1 || firstMax <= 0 || secondMax <= 0 ||
		first.Removes(protocol.DataComponentDamage) || second.Removes(protocol.DataComponentDamage) {
		return protocol.ItemStack{}, false
	}
	maxDamage := max(firstMax, secondMax)
	firstRemaining := firstMax - ClampDamage(first.Damage, firstMax)
	secondRemaining := secondMax - ClampDamage(second.Damage, secondMax)
	remaining := firstRemaining + secondRemaining + maxDamage*repairBonusPercent/100
	result := protocol.ItemStack{ItemID: first.ItemID, Count: 1}
	SetStackMaxDamage(&result, maxDamage)
	result.SetDamage(min(max(maxDamage-remaining, 0), maxDamage))
	for _, source := range []map[int32]int32{first.Enchantments, second.Enchantments} {
		for id, level := range source {
			if !EnchantmentInTag(id, "minecraft:curse") {
				continue
			}
			result.SetEnchantment(false, id, max(result.Enchantments[id], level))
		}
	}
	return result, true
}
