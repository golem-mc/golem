package rules

import (
	"math/big"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

const BundleUseTicks = 200

func IsBundle(item int32) bool {
	return registry.IsBundle(item)
}

func BundleDropsOnUseTick(tick int) bool {
	remaining := BundleUseTicks - tick
	return tick == 0 || (remaining < BundleUseTicks-10 && remaining%2 == 0)
}

func BundleRemoveFirst(bundle protocol.ItemStack) (rest, removed protocol.ItemStack, ok bool) {
	items := bundle.BundleContents()
	if len(items) == 0 {
		return bundle, protocol.ItemStack{}, false
	}
	rest = bundle
	rest.SetBundleContents(slices.Delete(slices.Clone(items), 0, 1))
	return rest, items[0], true
}

func BundleAccepts(stack protocol.ItemStack) bool {
	return !stack.Empty() && !registry.Item(stack.ItemID).IsShulkerBox()
}

func BundleItemWeight(stack protocol.ItemStack) (*big.Rat, bool) {
	if stack.Empty() {
		return nil, false
	}
	if contents, ok := stack.BundleContentsOf(); ok {
		inner := BundleItemsWeight(contents)
		return inner.Add(inner, big.NewRat(1, 16)), true
	}
	if !stack.Removes(protocol.DataComponentBundleContents) && registry.ItemHasComponentDefault(stack.ItemID, "minecraft:bundle_contents") {
		return big.NewRat(1, 16), true
	}
	if bees, ok := stack.BeesOf(); ok && len(bees) > 0 {
		return big.NewRat(1, 1), true
	}
	return big.NewRat(1, int64(registry.StackMaxStackSize(stack))), true
}

func BundleItemsWeight(items []protocol.ItemStack) *big.Rat {
	total := new(big.Rat)
	for _, item := range items {
		if weight, ok := BundleItemWeight(item); ok {
			total.Add(total, weight.Mul(weight, big.NewRat(int64(item.Count), 1)))
		}
	}
	return total
}
