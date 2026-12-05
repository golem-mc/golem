package inventory

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func StonecutterResult(input, index int32) (protocol.ItemStack, bool) {
	recipe, ok := stonecutterRecipe(input, index)
	if !ok {
		return protocol.ItemStack{}, false
	}
	return registry.RecipeResult(recipe.ID, protocol.ItemStack{ItemID: recipe.ResultID, Count: recipe.ResultCount}), true
}

func stonecutterRecipe(input, index int32) (registry.StonecutterRecipe, bool) {
	if index < 0 {
		return registry.StonecutterRecipe{}, false
	}
	for _, recipe := range registry.StonecutterRecipesNow() {
		if recipe.Input != input {
			continue
		}
		if index == 0 {
			return recipe, true
		}
		index--
	}
	return registry.StonecutterRecipe{}, false
}

func stonecutterAccepts(stack protocol.ItemStack) bool {
	for _, recipe := range registry.StonecutterRecipesNow() {
		if recipe.Input == stack.ItemID {
			return true
		}
	}
	return false
}

func stonecutterTake(view View, inv *player.Inventory, outcome *Outcome) {
	input := view.Menu[0]
	if input.Empty() {
		return
	}
	if result := view.Menu[StonecutterResultSlot]; !result.Empty() {
		outcome.Crafted = append(outcome.Crafted, result)
	}
	if view.StonecutterRecipe != "" {
		outcome.Recipes = append(outcome.Recipes, newRecipeCraft(view.StonecutterRecipe, view.Menu[:1]))
	}
	input.Count--
	if input.Count <= 0 {
		input = protocol.ItemStack{}
	}
	setStack(view, inv, 0, input, outcome)
	if input.Empty() {
		view.Menu[StonecutterResultSlot] = protocol.ItemStack{}
		outcome.touched(StonecutterResultSlot)
	}
	outcome.StonecutterTaken = true
}

var stonecutterResultSlot = resultSlot{slot: StonecutterResultSlot, output: identityStack, take: stonecutterTake}
