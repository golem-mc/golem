package rules

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func Wear(stack protocol.ItemStack, n int32) (after protocol.ItemStack, broke bool) {
	if n <= 0 || stack.Damage < 0 || !registry.StackDamageable(stack) {
		return stack, false
	}
	max := registry.StackMaxDamage(stack)
	if stack.Damage+n >= max {
		return protocol.ItemStack{}, true
	}
	stack.Damage += n
	return stack, false
}

func NextWearBreaks(stack protocol.ItemStack) bool {
	return registry.StackDamageable(stack) && stack.Damage >= registry.StackMaxDamage(stack)-1
}

func BreakStatus(slot int) (uint8, bool) {
	switch {
	case slot >= player.HotbarSlot && slot < player.HotbarSlot+player.HotbarSlots:
		return protocol.EntityStatusBreakMainHand, true
	case slot == player.OffHandSlot:
		return protocol.EntityStatusBreakOffHand, true
	case slot == player.ArmorSlot:
		return protocol.EntityStatusBreakHead, true
	case slot == player.ArmorSlot+1:
		return protocol.EntityStatusBreakChest, true
	case slot == player.ArmorSlot+2:
		return protocol.EntityStatusBreakLegs, true
	case slot == player.ArmorSlot+3:
		return protocol.EntityStatusBreakFeet, true
	}
	return 0, false
}
