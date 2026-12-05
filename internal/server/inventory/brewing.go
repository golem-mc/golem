package inventory

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func isPotionBottle(stack protocol.ItemStack) bool {
	return registry.ItemInPropertySet("minecraft:brewing_input", stack.ItemID) ||
		registry.Item(stack.ItemID).InTag(registry.ItemTagIDBrewingPotionInputs)
}

func IsBrewingFuel(stack protocol.ItemStack) bool { return registry.HasBrewingFuel(stack) }

func isBrewingIngredient(item registry.Item) bool {
	return registry.ItemInPropertySet("minecraft:brewing_reagent", int32(item))
}

func Brewable(slots []protocol.ItemStack) bool {
	if len(slots) < 4 {
		return false
	}
	ingredient := slots[3]
	if ingredient.Empty() || !isBrewingIngredient(registry.Item(ingredient.ItemID)) {
		return false
	}
	for _, bottle := range slots[:3] {
		if registry.BrewingMatch(bottle, ingredient) != nil {
			return true
		}
	}
	return false
}

func BrewingMix(ingredient, bottle protocol.ItemStack) protocol.ItemStack {
	recipe := registry.BrewingMatch(bottle, ingredient)
	if recipe == nil {
		return bottle
	}
	brewed := protocol.ItemStack{ItemID: recipe.ResultID, Count: 1}
	if recipe.ResultPotion >= 0 {
		brewed.SetPotion(recipe.ResultPotion)
	}
	return brewed
}
