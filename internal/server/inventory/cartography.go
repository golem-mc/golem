package inventory

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func RecomputeCartography(menu []protocol.ItemStack, mapState func(int32) (int8, bool, bool)) (stored bool) {
	result := cartographyResult(menu[0], menu[1], mapState)
	if result.Equal(menu[CartographyResultSlot]) {
		return false
	}
	menu[CartographyResultSlot] = result
	return true
}

func cartographyResult(mapStack, additional protocol.ItemStack, mapState func(int32) (int8, bool, bool)) protocol.ItemStack {
	mapID, ok := mapStack.MapIDOf()
	if mapStack.Empty() || additional.Empty() || !ok {
		return protocol.ItemStack{}
	}
	var scale int8
	var locked bool
	if mapState != nil {
		if scale, locked, ok = mapState(mapID); !ok {
			return protocol.ItemStack{}
		}
	}
	result := mapStack
	switch registry.Item(additional.ItemID) {
	case registry.ItemPaper:
		if !registry.Item(mapStack.ItemID).InTag(registry.ItemTagIDExtendableMaps) || locked || scale >= 4 {
			return protocol.ItemStack{}
		}
		result.Count = 1
		result.SetMapPostProcessing(protocol.MapPostProcessingScale)
	case registry.ItemGlassPane:
		if locked {
			return protocol.ItemStack{}
		}
		result.Count = 1
		result.SetMapPostProcessing(protocol.MapPostProcessingLock)
	case registry.ItemMap:
		result.Count = 2
	default:
		return protocol.ItemStack{}
	}
	return result
}

func isCartographyMap(stack protocol.ItemStack) bool {
	_, ok := stack.MapIDOf()
	return ok
}

func isCartographyAddition(stack protocol.ItemStack) bool {
	switch registry.Item(stack.ItemID) {
	case registry.ItemPaper, registry.ItemMap, registry.ItemGlassPane:
		return true
	}
	return false
}

func cartographyTake(view View, inv *player.Inventory, outcome *Outcome) {
	for slot := range int32(CartographyResultSlot) {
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
	if stored := RecomputeCartography(view.Menu, inv.MapState); stored {
		outcome.touched(CartographyResultSlot)
	}
	outcome.CartographyTaken = true
}

var cartographyResultSlot = resultSlot{slot: CartographyResultSlot, output: (*player.Inventory).TakeCraft, take: cartographyTake}
