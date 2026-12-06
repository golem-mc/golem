package inventory

import (
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

const loomMaxLayers = 6

const loomNoItemPatterns = "minecraft:no_item_required"

func isLoomBanner(stack protocol.ItemStack) bool { return registry.IsBannerItem(stack.ItemID) }

func isLoomDye(stack protocol.ItemStack) bool {
	if !registry.Item(stack.ItemID).InTag(registry.ItemTagIDLoomDyes) {
		return false
	}
	_, ok := registry.StackDyeColour(stack)
	return ok
}

func isLoomPatternItem(stack protocol.ItemStack) bool {
	if !registry.Item(stack.ItemID).InTag(registry.ItemTagIDLoomPatterns) {
		return false
	}
	_, ok := registry.StackBannerPatterns(stack)
	return ok
}

func loomPatternsFor(pattern protocol.ItemStack) []int32 {
	if pattern.Empty() {
		return registry.BannerPatternTagIDs(loomNoItemPatterns)
	}
	ids, _ := registry.StackBannerPatterns(pattern)
	return ids
}

func loomResult(menu []protocol.ItemStack, pattern int32) protocol.ItemStack {
	banner, dye := menu[0], menu[1]
	if banner.Empty() || dye.Empty() {
		return protocol.ItemStack{}
	}
	colour, ok := registry.StackDyeColour(dye)
	if !ok {
		return protocol.ItemStack{}
	}
	layers, _ := banner.BannerPatternsOf()
	layers = append(slices.Clone(layers), protocol.BannerPatternLayer{Pattern: pattern, Dye: colour})
	result := banner
	result.Count = 1
	result.SetBannerPatterns(layers)
	return result
}

func (w *Window) setLoomResult(result protocol.ItemStack, outcome *Outcome) {
	if result.Equal(w.Menu[LoomResultSlot]) {
		return
	}
	w.Menu[LoomResultSlot] = result
	if outcome != nil {
		outcome.Announce = append(outcome.Announce, LoomResultSlot)
	}
}

func (w *Window) loomInputsChanged(outcome *Outcome) {
	if w.Menu[0].Empty() || w.Menu[1].Empty() {
		w.setLoomResult(protocol.ItemStack{}, outcome)
		w.LoomPatterns = nil
		w.LoomSelected = -1
		return
	}
	previous := w.LoomPatterns
	valid := w.LoomSelected >= 0 && int(w.LoomSelected) < len(previous)
	w.LoomPatterns = loomPatternsFor(w.Menu[2])
	display := int32(-1)
	switch {
	case len(w.LoomPatterns) == 1:
		w.LoomSelected = 0
		display = w.LoomPatterns[0]
	case !valid:
		w.LoomSelected = -1
	default:
		kept := slices.Index(w.LoomPatterns, previous[w.LoomSelected])
		w.LoomSelected = int32(kept)
		if kept >= 0 {
			display = w.LoomPatterns[kept]
		}
	}
	if display < 0 {
		w.setLoomResult(protocol.ItemStack{}, outcome)
		return
	}
	if layers, _ := w.Menu[0].BannerPatternsOf(); len(layers) >= loomMaxLayers {
		w.LoomSelected = -1
		w.setLoomResult(protocol.ItemStack{}, outcome)
		return
	}
	w.setLoomResult(loomResult(w.Menu[:], display), outcome)
}

func (w *Window) PickLoom(button int32) (result protocol.ItemStack, changed, ok bool) {
	if button < 0 || int(button) >= len(w.LoomPatterns) {
		return protocol.ItemStack{}, false, false
	}
	w.LoomSelected = button
	result = loomResult(w.Menu[:], w.LoomPatterns[button])
	changed = !result.Equal(w.Menu[LoomResultSlot])
	w.Menu[LoomResultSlot] = result
	return result, changed, true
}

func loomTake(view View, inv *player.Inventory, outcome *Outcome) {
	for slot := range int32(2) {
		input := view.Menu[slot]
		if input.Empty() {
			continue
		}
		input.Count--
		if input.Count <= 0 {
			input = protocol.ItemStack{}
		}
		setStack(view, inv, slot, input, outcome)
	}
	switch {
	case view.Loom != nil:
		view.Loom.loomInputsChanged(outcome)
	case view.Menu[0].Empty() || view.Menu[1].Empty():
		view.Menu[LoomResultSlot] = protocol.ItemStack{}
		outcome.touched(LoomResultSlot)
	}
	outcome.LoomTaken = true
}

var loomResultSlot = resultSlot{slot: LoomResultSlot, output: identityStack, take: loomTake}

func identityStack(_ *player.Inventory, stack protocol.ItemStack) protocol.ItemStack { return stack }

func loomCollect(s *Session, view View, inv *player.Inventory, outcome *Outcome) {
	result := view.Menu[LoomResultSlot]
	if result.Empty() || !sameStack(s.Carried, result) || stackMax(s.Carried)-s.Carried.Count < result.Count {
		return
	}
	s.Carried.Count += result.Count
	loomTake(view, inv, outcome)
}
