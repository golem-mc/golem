package rules

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func DefaultUseIsInstant(stack protocol.ItemStack) bool {
	if IsBundle(stack.ItemID) {
		return false
	}
	if use, ok := registry.StackConsumable(stack); ok {
		return ConsumeTicks(use.Seconds) <= 0
	}
	_, blocks := registry.StackBlocksAttacks(stack)
	return !blocks && registry.StackKineticWeapon(stack) == nil
}
