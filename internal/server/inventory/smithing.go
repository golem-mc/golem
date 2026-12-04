package inventory

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

// The smithing table's part of a click: Menu[0] template, Menu[1] base,
// Menu[2] addition, Menu[3] the stored result, recomputed here and by
// internal/server/smithing.go's input hooks. A take spends one of each input and the
// rest refill the result.
// vanilla: SmithingMenu

// RecomputeSmithing recomputes Menu[3] from the inputs, storing it when it
// differs; stored reports which.
// vanilla: SmithingMenu.createResult
func RecomputeSmithing(menu []protocol.ItemStack) (stored bool) {
	result := registry.SmithingResult(menu[0], menu[1], menu[2])
	if result.Equal(menu[SmithingResultSlot]) {
		return false
	}
	menu[SmithingResultSlot] = result
	return true
}

// smithingTake spends one of each input and recomputes; emptied inputs, or a
// trim the base already wears, leave it empty.
// vanilla: SmithingMenu.onTake, the recompute the spent inputs trigger
func smithingTake(view View, inv *player.Inventory, outcome *Outcome) {
	if id, _ := registry.SmithingMatch(view.Menu[0], view.Menu[1], view.Menu[2]); id != "" {
		craft := newRecipeCraft(id, view.Menu[:SmithingResultSlot])
		outcome.Recipes = append(outcome.Recipes, craft)
	}
	// vanilla: SmithingMenu.onTake, ItemStack.onCraftedBy
	if result := view.Menu[SmithingResultSlot]; !result.Empty() {
		outcome.Crafted = append(outcome.Crafted, result)
	}
	for slot := range int32(SmithingResultSlot) {
		input := view.Stack(inv, slot)
		if input.Empty() {
			continue
		}
		input.Count--
		if input.Count <= 0 {
			input = protocol.ItemStack{}
		}
		setStack(view, inv, slot, input, outcome)
	}
	if stored := RecomputeSmithing(view.Menu); stored {
		outcome.touched(SmithingResultSlot)
	}
	outcome.SmithingTaken = true
}

// smithingResultSlot is the result slot's click handling.
var smithingResultSlot = resultSlot{slot: SmithingResultSlot, output: identityStack, take: smithingTake}

// smithingAccepts reports whether an empty input takes the stack's kind:
// template, base or addition by its property set.
// vanilla: SmithingMenu.canMoveIntoInputSlots
func smithingAccepts(view View, inv *player.Inventory, stack protocol.ItemStack) bool {
	for slot, set := range []string{smithingTemplateSet, smithingBaseSet, smithingAdditionSet} {
		if registry.ItemInPropertySet(set, stack.ItemID) && view.Stack(inv, int32(slot)).Empty() {
			return true
		}
	}
	return false
}
