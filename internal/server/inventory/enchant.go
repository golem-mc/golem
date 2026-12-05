package inventory

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

func EnchantStartProps(seed int32) [protocol.EnchantPropertyCount]int32 {
	var props [protocol.EnchantPropertyCount]int32
	props[protocol.EnchantPropertySeed] = seed
	props[protocol.EnchantPropertyEnchant0] = -1
	props[protocol.EnchantPropertyEnchant1] = -1
	props[protocol.EnchantPropertyEnchant2] = -1
	props[protocol.EnchantPropertyLevel0] = -1
	props[protocol.EnchantPropertyLevel1] = -1
	props[protocol.EnchantPropertyLevel2] = -1
	return props
}

func EnchantProps(seed int32, shelves int, item protocol.ItemStack) [protocol.EnchantPropertyCount]int32 {
	costs, clues, levels := rules.EnchantOffers(seed, shelves, item)
	var props [protocol.EnchantPropertyCount]int32
	copy(props[:3], costs[:])
	props[protocol.EnchantPropertySeed] = seed
	copy(props[protocol.EnchantPropertyEnchant0:], clues[:])
	copy(props[protocol.EnchantPropertyLevel0:], levels[:])
	return props
}

type EnchantPlan struct {
	Offers   []rules.EnchOffer
	Cost     int32
	Required int32
}

func PlanEnchant(menu []protocol.ItemStack, button, seed int32, costs [3]int32, level int32, creative bool) (EnchantPlan, bool) {
	item := menu[0]
	cost := button + 1
	lapis := menu[1]
	if (lapis.Empty() || lapis.Count < cost) && !creative {
		return EnchantPlan{}, false
	}
	if costs[button] <= 0 || item.Empty() {
		return EnchantPlan{}, false
	}
	if !creative && (level < cost || level < costs[button]) {
		return EnchantPlan{}, false
	}
	offers := rules.EnchantList(rules.NewJavaRandom(int64(seed)), seed, int(button),
		item, int(costs[button]))
	if len(offers) == 0 {
		return EnchantPlan{}, false
	}
	return EnchantPlan{Offers: offers, Cost: cost, Required: costs[button]}, true
}

func EnchantPress(menu []protocol.ItemStack, button, seed int32, costs [3]int32, level int32, creative bool) (int32, bool) {
	plan, ok := PlanEnchant(menu, button, seed, costs, level, creative)
	if !ok || !ApplyEnchant(menu, plan, creative) {
		return 0, false
	}
	return plan.Cost, true
}

func ApplyEnchant(menu []protocol.ItemStack, plan EnchantPlan, creative bool) bool {
	item := menu[0]
	lapis := menu[1]
	cost := plan.Cost
	if item.Empty() || (!creative && (lapis.Empty() || lapis.Count < cost)) {
		return false
	}
	offers := plan.Offers
	var enchanted protocol.ItemStack
	isBook := false
	if registry.Item(item.ItemID) == registry.ItemBook {
		isBook = true
		enchanted = item
		enchanted.ItemID = int32(registry.ItemEnchantedBook)
	} else {
		enchanted = item
		enchanted.SetEnchantments(false, nil)
		enchanted.SetEnchantments(true, nil)
	}
	for _, offer := range offers {
		levels := enchanted.Enchantments
		if isBook {
			levels = enchanted.StoredEnchantments
		}
		enchanted.SetEnchantment(isBook, offer.Enchantment, max(levels[offer.Enchantment], offer.Level))
	}
	if !creative {
		lapis.Count -= cost
		if lapis.Count <= 0 {
			lapis = protocol.ItemStack{}
		}
	}
	menu[0] = enchanted
	menu[1] = lapis
	return true
}
