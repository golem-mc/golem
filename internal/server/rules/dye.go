package rules

import (
	"math/rand"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func DyeItemColour(stack protocol.ItemStack) (string, bool) {
	if !registry.Item(stack.ItemID).InTag(registry.ItemTagIDDyes) {
		return "", false
	}
	c, ok := registry.StackDyeColour(stack)
	if !ok {
		return "", false
	}
	return registry.DyeNames[c], true
}

func MixedWoolColour(first, second string, rng *rand.Rand) string {
	a, okA := dyeItemID(first)
	b, okB := dyeItemID(second)
	if okA && okB {
		cells := []protocol.ItemStack{{ItemID: a, Count: 1}, {ItemID: b, Count: 1}}
		if colour, ok := DyeItemColour(registry.CraftResult(cells, 2)); ok {
			return colour
		}
	}
	if rng.Intn(2) == 1 {
		return first
	}
	return second
}

func dyeItemID(colour string) (int32, bool) {
	return registry.ItemID(registry.Qualify(colour + "_dye"))
}
