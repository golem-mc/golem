package rules

import "github.com/golem-mc/golem/internal/protocol"

func DestroyedContents(stack protocol.ItemStack, isBlockItem bool) []protocol.ItemStack {
	switch {
	case IsBundle(stack.ItemID):
		return stack.BundleContents()
	case isBlockItem:
		return stack.Container
	}
	return nil
}
