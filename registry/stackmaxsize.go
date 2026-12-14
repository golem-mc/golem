package registry

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

// StackMaxStackSize returns how many of the stack's item one slot holds: its own max_stack_size, 1 when the patch removes it, else the item's.
func StackMaxStackSize(stack protocol.ItemStack) int32 {
	return StackMaxStackSizePtr(&stack)
}

// StackMaxStackSizePtr is StackMaxStackSize without copying stack by value.
func StackMaxStackSizePtr(stack *protocol.ItemStack) int32 {
	if len(stack.Raw) != 0 {
		if n, ok := stack.MaxStackSizeOf(); ok {
			return n
		}
	}
	if stack.Removed != (protocol.Removals{}) && stack.Removes(protocol.DataComponentMaxStackSize) {
		return 1
	}
	return MaxStackSize(stack.ItemID)
}

func withMaxStackSizeTag(components nbt.Compound, stack protocol.ItemStack) {
	n, ok := stack.MaxStackSizeOf()
	if !ok {
		return
	}
	components["minecraft:max_stack_size"] = nbt.Int(n)
}

// StackComponentsValid reports whether the stack is not both damageable and stackable.
func StackComponentsValid(stack protocol.ItemStack) bool {
	return StackMaxDamage(stack) <= 0 || StackMaxStackSize(stack) <= 1
}

func readMaxStackSizeComponent(stack *protocol.ItemStack, value nbt.Tag, exact bool) bool {
	size, ok := nbt.IntValue(value)
	if !ok || size < protocol.MinMaxStackSize || size > protocol.MaxMaxStackSize {
		return false
	}
	if !exact && size == MaxStackSize(stack.ItemID) {
		stack.ResetComponent(protocol.DataComponentMaxStackSize)
		return true
	}
	stack.SetMaxStackSize(size)
	return true
}
