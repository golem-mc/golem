package inventory

import (
	"iter"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
)

type Handback struct {
	Slots []int

	Dropped []protocol.ItemStack

	Visible bool

	drop bool
}

func (h *Handback) Changed() bool { return len(h.Slots) > 0 || len(h.Dropped) > 0 }

func (s *Session) Close(view View, inv *player.Inventory, own, drop bool) Handback {
	s.CancelDrag()
	h := Handback{drop: drop}
	if own {
		if view.Kind == KindPlayer {
			h.give(inv, s.takeCarried())
		}
		h.stacks(inv, inv.Slots[playerCraftingGrid:playerCraftingGrid+playerGridSlots])
	}
	if view.Kind == KindPlayer {
		return h
	}
	h.give(inv, s.takeCarried())
	switch view.Kind {
	case KindCrafting:
		h.stacks(inv, view.Grid)
	case KindEnchant:
		h.stacks(inv, view.Menu)
	case KindAnvil:
		h.stacks(inv, view.Menu[:AnvilResultSlot])
	case KindStonecutter:
		h.stacks(inv, view.Menu[:StonecutterResultSlot])
	case KindSmithing:
		h.stacks(inv, view.Menu[:SmithingResultSlot])
	case KindGrindstone:
		h.stacks(inv, view.Menu[:GrindstoneResultSlot])
	case KindCartography:
		h.stacks(inv, view.Menu[:CartographyResultSlot])
	case KindLoom:
		h.stacks(inv, view.Menu[:LoomResultSlot])
	case KindMerchant:
		h.stacks(inv, view.Menu[:MerchantResultSlot])
	case KindBeacon:
		if stack := view.Menu[0]; !stack.Empty() {
			view.Menu[0] = protocol.ItemStack{}
			h.Dropped = append(h.Dropped, stack)
		}
	}
	return h
}

func (s *Session) takeCarried() protocol.ItemStack {
	held := s.Carried
	s.Carried = protocol.ItemStack{}
	return held
}

func (h *Handback) stacks(inv *player.Inventory, stacks []protocol.ItemStack) {
	for i, stack := range stacks {
		stacks[i] = protocol.ItemStack{}
		h.give(inv, stack)
	}
}

func (h *Handback) give(inv *player.Inventory, stack protocol.ItemStack) {
	if stack.Empty() {
		return
	}
	if h.drop {
		h.Dropped = append(h.Dropped, stack)
		return
	}
	left, slots := placeBack(inv, stack)
	if !left.Empty() {
		h.Dropped = append(h.Dropped, left)
	}
	for _, slot := range slots {
		h.Slots = append(h.Slots, slot)
		h.Visible = h.Visible || player.VisibleSlot(inv, slot)
	}
}

func placeBack(inv *player.Inventory, stack protocol.ItemStack) (protocol.ItemStack, []int) {
	var slots []int
	put := func(slot int) {
		into := inv.Slots[slot]
		var n int32
		switch {
		case into.Empty():
			n = min(stackMax(stack), stack.Count)
			into = stack
			into.Count = n
		case sameStack(stack, into) && into.Count < stackMax(into):
			n = min(stackMax(into)-into.Count, stack.Count)
			into.Count += n
		default:
			return
		}
		inv.Set(slot, into)
		stack.Count -= n
		slots = append(slots, slot)
	}

	partial := []int{player.HotbarSlot + int(inv.Selected), player.OffHandSlot}
	for slot := range inventoryOrder() {
		partial = append(partial, slot)
	}
	for _, slot := range partial {
		if stack.Empty() {
			break
		}
		if !inv.Slots[slot].Empty() {
			put(slot)
		}
	}
	for slot := range inventoryOrder() {
		if stack.Empty() {
			break
		}
		if inv.Slots[slot].Empty() {
			put(slot)
		}
	}
	return stack, slots
}

func inventoryOrder() iter.Seq[int] {
	return func(yield func(int) bool) {
		for i := range player.HotbarSlots {
			if !yield(player.HotbarSlot + i) {
				return
			}
		}
		for i := range player.MainInvSlots - player.HotbarSlots {
			if !yield(player.MainSlot + i) {
				return
			}
		}
	}
}
