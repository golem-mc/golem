package inventory

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func RecomputeSmithing(menu []protocol.ItemStack) (stored bool) {
	result := registry.SmithingResult(menu[0], menu[1], menu[2])
	if result.Equal(menu[SmithingResultSlot]) {
		return false
	}
	menu[SmithingResultSlot] = result
	return true
}

func smithingTake(view View, inv *player.Inventory, outcome *Outcome) {
	if id, _ := registry.SmithingMatch(view.Menu[0], view.Menu[1], view.Menu[2]); id != "" {
		craft := newRecipeCraft(id, view.Menu[:SmithingResultSlot])
		outcome.Recipes = append(outcome.Recipes, craft)
	}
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

var smithingResultSlot = resultSlot{slot: SmithingResultSlot, output: identityStack, take: smithingTake, loseRest: true}

func smithingAccepts(view View, inv *player.Inventory, stack protocol.ItemStack) bool {
	for slot, set := range []string{smithingTemplateSet, smithingBaseSet, smithingAdditionSet} {
		if registry.ItemInPropertySet(set, stack.ItemID) && view.Stack(inv, int32(slot)).Empty() {
			return true
		}
	}
	return false
}
