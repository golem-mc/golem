package inventory

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

// creative and xpLevel are read before the inventory lock: their accessors take it.
func (s *Session) Click(view View, inv *player.Inventory, mode, button, slot int32, creative bool, xpLevel int32, outcome *Outcome) bool {
	outcome.creative, outcome.xpLevel = creative, xpLevel
	if !view.Kind.Cooking() {
		return s.click(view, inv, mode, button, slot, creative, xpLevel, outcome)
	}
	before := view.Stack(inv, furnaceResultSlot)
	ok := s.click(view, inv, mode, button, slot, creative, xpLevel, outcome)
	if after := view.Stack(inv, furnaceResultSlot); !before.Empty() && outcome.ResultTaken {
		taken := before
		if after.ItemID == before.ItemID {
			taken.Count -= after.Count
		}
		if taken.Count > 0 {
			outcome.Crafted = append(outcome.Crafted, taken)
		}
	}
	return ok
}

func (s *Session) click(view View, inv *player.Inventory, mode, button, slot int32, creative bool, xpLevel int32, outcome *Outcome) bool {
	s.CancelDrag()

	switch mode {
	case protocol.ClickModePickup:
		if slot == -999 {
			if s.Carried.Empty() {
				return true
			}
			drop := s.Carried
			if button == 1 {
				drop.Count = 1
			}
			s.Carried.Count -= drop.Count
			if s.Carried.Count <= 0 {
				s.Carried = protocol.ItemStack{}
			}
			outcome.throw(drop)
			return true
		}
		if !view.addresses(slot) {
			return true
		}
		clickPickup(s, view, inv, button, slot, creative, xpLevel, outcome)

	case protocol.ClickModeQuickMove:
		if !view.addresses(slot) {
			return true
		}
		quickMove(view, inv, slot, creative, xpLevel, outcome)

	case protocol.ClickModeSwap:
		if !view.addresses(slot) {
			return true
		}
		hotbarSwap(view, inv, button, slot, creative, xpLevel, outcome)

	case protocol.ClickModeClone:
		if !creative || !s.Carried.Empty() {
			return true
		}
		if stack := view.Stack(inv, slot); !stack.Empty() {
			clone := stack
			clone.Count = stackMax(stack)
			if view.isCartographyResult(slot) {
				clone = inv.TakeCraft(clone)
			}
			s.Carried = clone
		}

	case protocol.ClickModeThrow:
		throwFromSlot(s, view, inv, button, slot, creative, xpLevel, outcome)

	case protocol.ClickModeCollect:
		if !view.addresses(slot) {
			return true
		}
		collectStack(s, view, inv, slot, button, creative, xpLevel, outcome)

	default:
		return false
	}
	return true
}

func stackMax(stack protocol.ItemStack) int32 {
	return registry.StackMaxStackSize(stack)
}

func sameStack(stack, into protocol.ItemStack) bool {
	return stack.Same(into)
}

func takeResult(s *Session, stored, given protocol.ItemStack) bool {
	if stored.Empty() {
		return false
	}
	held := s.Carried
	if held.Empty() {
		s.Carried = given
		return true
	}
	if !sameStack(held, stored) || stackMax(held)-held.Count < stored.Count {
		return false
	}
	s.Carried.Count += stored.Count
	return true
}

func clickPickup(s *Session, view View, inv *player.Inventory, button, slot int32, creative bool, xpLevel int32, outcome *Outcome) {
	if r := view.resultSlotAt(slot); r != nil {
		r.fromResult(s, view, inv, outcome)
		return
	}
	if view.isResult(slot) {
		craftFromResult(s, view, inv, button, outcome)
		return
	}
	if bundleStackedOnOther(s, view, inv, button, slot, creative, xpLevel, outcome) ||
		bundleOtherStackedOnMe(s, view, inv, button, slot, creative, xpLevel, outcome) {
		return
	}

	stack := view.Stack(inv, slot)
	held := s.Carried
	if boundArmour(view, inv, slot, creative) {
		return
	}
	switch {
	case held.Empty() && button == 0:
		if stack.Empty() {
			return
		}
		setStack(view, inv, slot, protocol.ItemStack{}, outcome)
		s.Carried = stack
		outcome.tookFurnaceResult(view, slot)

	case held.Empty():
		if stack.Empty() {
			return
		}
		take := (stack.Count + 1) / 2
		left := stack
		left.Count = stack.Count - take
		setStack(view, inv, slot, left, outcome)
		taken := stack
		taken.Count = take
		s.Carried = taken
		outcome.tookFurnaceResult(view, slot)

	case button == 0:
		switch {
		case stack.Empty():
			if view.placeable(slot, held) {
				n := min(held.Count, view.slotLimit(slot, held))
				placed := held
				placed.Count = n
				setStack(view, inv, slot, placed, outcome)
				held.Count -= n
				if held.Count <= 0 {
					held = protocol.ItemStack{}
				}
				s.Carried = held
			}
		case view.placeable(slot, held) && sameStack(stack, held) && stack.Count < view.slotLimit(slot, stack):
			n := min(view.slotLimit(slot, stack)-stack.Count, held.Count)
			stack.Count += n
			setStack(view, inv, slot, stack, outcome)
			s.Carried.Count -= n
			if s.Carried.Count <= 0 {
				s.Carried = protocol.ItemStack{}
			}
		case !view.placeable(slot, held) && sameStack(stack, held):
			n := stack.Count
			if stackMax(stack)-held.Count < n {
				return
			}
			left := stack
			left.Count = stack.Count - n
			if left.Count <= 0 {
				left = protocol.ItemStack{}
			}
			setStack(view, inv, slot, left, outcome)
			s.Carried.Count += n
			outcome.tookFurnaceResult(view, slot)
		case !sameStack(stack, held) && view.placeable(slot, held) && held.Count <= view.slotLimit(slot, held):
			setStack(view, inv, slot, held, outcome)
			s.Carried = stack
		}

	default:
		switch {
		case stack.Empty():
			if view.placeable(slot, held) {
				one := held
				one.Count = 1
				setStack(view, inv, slot, one, outcome)
				s.Carried.Count--
				if s.Carried.Count <= 0 {
					s.Carried = protocol.ItemStack{}
				}
			}
		case view.placeable(slot, held) && sameStack(stack, held) && stack.Count < view.slotLimit(slot, stack):
			stack.Count++
			setStack(view, inv, slot, stack, outcome)
			s.Carried.Count--
			if s.Carried.Count <= 0 {
				s.Carried = protocol.ItemStack{}
			}
		case !view.placeable(slot, held) && sameStack(stack, held):
			n := stack.Count
			if stackMax(stack)-held.Count < n {
				return
			}
			left := stack
			left.Count = stack.Count - n
			if left.Count <= 0 {
				left = protocol.ItemStack{}
			}
			setStack(view, inv, slot, left, outcome)
			s.Carried.Count += n
			outcome.tookFurnaceResult(view, slot)
		case !sameStack(stack, held) && view.placeable(slot, held) && held.Count <= view.slotLimit(slot, held):
			setStack(view, inv, slot, held, outcome)
			s.Carried = stack
		}
	}
}

func (v View) SetStack(inv *player.Inventory, slot int32, stack protocol.ItemStack, outcome *Outcome) {
	setStack(v, inv, slot, stack, outcome)
}

func setStack(view View, inv *player.Inventory, slot int32, stack protocol.ItemStack, outcome *Outcome) {
	loc, index := view.resolve(slot)
	if view.Kind == KindBrewingStand && slot < brewingBottleSlots {
		outcome.replaced = view.Stack(inv, slot)
	}
	switch loc {
	case slotInv:
		inv.Set(index, stack)
		outcome.touched(slot)
		if player.VisibleSlot(inv, index) {
			outcome.Visible = true
		}
	case slotGrid:
		view.Grid[index] = stack
		outcome.touched(slot)
	case slotMenu:
		view.Menu[index] = stack
		outcome.touched(slot)
	case slotEntity:
		view.Entity.Put(index, stack)
		outcome.touched(slot)
		outcome.EntitySlots = append(outcome.EntitySlots, slot)
	}
	switch {
	case view.Kind == KindPlayer && loc == slotInv &&
		index >= playerCraftingGrid && index < playerCraftingGrid+playerGridSlots:
		outcome.touched(playerCraftingResult)
	case view.Kind == KindCrafting && loc == slotGrid:
		outcome.touched(craftingTableResult)
	case view.Kind == KindCrafter && loc == slotGrid:
		outcome.touched(view.InvBase() + player.MainInvSlots)
	}
}

func throwFromSlot(s *Session, view View, inv *player.Inventory, button, slot int32, creative bool, xpLevel int32, outcome *Outcome) {
	if !s.Carried.Empty() {
		return
	}
	if r := view.resultSlotAt(slot); r != nil {
		r.throw(view, inv, button, outcome)
		return
	}
	if view.isResult(slot) {
		throwResult(view, inv, button, outcome)
		return
	}
	stack := view.Stack(inv, slot)
	if stack.Empty() || boundArmour(view, inv, slot, creative) {
		return
	}
	drop := stack
	if button == 0 {
		drop.Count = 1
	}
	left := stack
	left.Count = stack.Count - drop.Count
	if left.Count <= 0 {
		left = protocol.ItemStack{}
	}
	setStack(view, inv, slot, left, outcome)
	outcome.tookFurnaceResult(view, slot)
	outcome.throw(drop)
}

func throwResult(view View, inv *player.Inventory, button int32, outcome *Outcome) {
	if view.Kind == KindCrafter {
		return
	}
	cells, width, ok := view.gridOf(inv)
	if !ok {
		return
	}
	for {
		id, result := inv.CraftMatch(cells, width)
		if result.Empty() {
			return
		}
		counted := result
		if button == 0 {
			counted.Count = 1
		}
		outcome.Crafted = append(outcome.Crafted, counted)
		consumeGrid(view, inv, cells, id, outcome)
		outcome.throw(inv.TakeCraft(result))
		if button == 0 {
			return
		}
		_, next := inv.CraftMatch(cells, width)
		if next.Empty() || next.ItemID != result.ItemID {
			return
		}
	}
}
