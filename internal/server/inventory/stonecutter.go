package inventory

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

// The stonecutter's part of a click: Menu[0] the input, Menu[1] the stored
// cut of the selected recipe, filled and cleared by internal/server/stonecutter.go. A
// take spends one input; the cut stays on offer until the take that spends
// the last piece, which clears it.
// vanilla: StonecutterMenu

// StonecutterResult is the input's index'th recipe output, in the join's
// Update Recipes order; false when the item has no such recipe.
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

// stonecutterAccepts reports whether some recipe cuts the item, which
// shift-click routing asks; the input slot itself takes anything.
func stonecutterAccepts(stack protocol.ItemStack) bool {
	for _, recipe := range registry.StonecutterRecipesNow() {
		if recipe.Input == stack.ItemID {
			return true
		}
	}
	return false
}

// stonecutterTake awards the selected recipe and spends one input.
// vanilla: StonecutterMenu$2.onTake, the input's change clearing the result
func stonecutterTake(view View, inv *player.Inventory, outcome *Outcome) {
	input := view.Menu[0]
	if input.Empty() {
		return
	}
	// vanilla: StonecutterMenu result slot onTake, ItemStack.onCraftedBy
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

// stonecutterResultSlot is the result slot's click handling.
var stonecutterResultSlot = resultSlot{slot: StonecutterResultSlot, output: identityStack, take: stonecutterTake}
