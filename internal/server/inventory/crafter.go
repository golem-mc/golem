package inventory

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func CrafterCraft(cells []protocol.ItemStack) (craft RecipeCraft, items []protocol.ItemStack, ok bool) {
	id, result := registry.CraftMatch(cells, 3)
	if result.Empty() {
		return RecipeCraft{}, nil, false
	}
	craft = newRecipeCraft(id, cells)
	items = append(items, result)
	for _, remainder := range registry.CraftRemainders(cells) {
		if !remainder.Empty() {
			items = append(items, remainder)
		}
	}
	return craft, items, true
}

func CrafterSpend(b Block) {
	for slot, cell := range b.Stacks() {
		if cell.Empty() {
			continue
		}
		cell.Count--
		if cell.Count <= 0 {
			cell = protocol.ItemStack{}
		}
		b.Put(slot, cell)
	}
}

func containerStackLimit(b Block, stack protocol.ItemStack) int32 {
	switch b.Kind() {
	case KindJukebox, KindChiseledBookshelf, KindComposterInput, KindComposterOutput, KindComposterFull:
		return 1
	}
	return registry.StackMaxStackSize(stack)
}

func CrafterPour(dest Block, stack protocol.ItemStack, face int32) (left protocol.ItemStack, intoEmpty bool) {
	if dest.Kind() != KindCrafter && stack.Count <= containerStackLimit(dest, stack) {
		return AddItem(dest, stack, face, true)
	}
	for !stack.Empty() {
		one := stack
		one.Count = 1
		rest, into := AddItem(dest, one, face, true)
		intoEmpty = intoEmpty || into
		if !rest.Empty() {
			break
		}
		stack.Count--
	}
	return stack, intoEmpty
}
