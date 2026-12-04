package inventory

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
)

// resultSlot is the click handling of a station's result slot, which takes
// its inputs when the output leaves it.
type resultSlot struct {
	slot int32
	// offer is what a take would hand over, empty when it cannot happen;
	// nil is the stored result.
	offer func(View, *player.Inventory, *Outcome) protocol.ItemStack
	// output is what a take hands over, called only for a take that happens.
	output func(*player.Inventory, protocol.ItemStack) protocol.ItemStack
	// take spends the inputs and flags the outcome for the take's sound.
	take func(View, *player.Inventory, *Outcome)
	// once ends a shift click and a Ctrl+Q after one take.
	once bool
	// loseRest leaves a shift click's remainder to the recompute instead of
	// dropping it.
	loseRest bool
	// sameItem repeats only while the result is still the same item.
	sameItem bool
}

func (r *resultSlot) offered(view View, inv *player.Inventory, outcome *Outcome) protocol.ItemStack {
	if r.offer == nil {
		return view.Menu[r.slot]
	}
	return r.offer(view, inv, outcome)
}

// fromResult is mode 0: the whole result onto an empty cursor or the same
// item with room for all.
// vanilla: AbstractContainerMenu.doClick PICKUP, Slot.tryRemove
func (r *resultSlot) fromResult(s *Session, view View, inv *player.Inventory, outcome *Outcome) {
	stored := r.offered(view, inv, outcome)
	// takeResult hands given over only onto an empty cursor.
	given := stored
	if s.Carried.Empty() && !stored.Empty() {
		given = r.output(inv, stored)
	}
	if !takeResult(s, stored, given) {
		return
	}
	r.take(view, inv, outcome)
}

// shiftFromResult is mode 1: the output moves into the player's things,
// hotbar end first, once per take, while it lands somewhere and the inputs
// last.
// vanilla: AbstractContainerMenu.doClick QUICK_MOVE, repeating while the
// clicked slot still holds what it moved
func (r *resultSlot) shiftFromResult(view View, inv *player.Inventory, outcome *Outcome) {
	base := view.InvBase()
	targets := playerSectionSlots(base, base+player.MainInvSlots)
	for {
		result := r.offered(view, inv, outcome)
		if result.Empty() {
			return
		}
		left := moveIntoStacks(view, inv, r.output(inv, result), targets, true, outcome)
		if left.Count == result.Count {
			return
		}
		if left.Count > 0 && !r.loseRest {
			outcome.Dropped = append(outcome.Dropped, left)
		}
		r.take(view, inv, outcome)
		if r.once || r.sameItem && view.Menu[r.slot].ItemID != result.ItemID {
			return
		}
	}
}

// swap is mode 2: the output into an empty hotbar slot, spending the
// inputs.
// vanilla: AbstractContainerMenu.doClick SWAP
func (r *resultSlot) swap(view View, inv *player.Inventory, button int32, outcome *Outcome) {
	invSlot, ok := swapButtonSlot(button)
	if !ok {
		return
	}
	stored := r.offered(view, inv, outcome)
	if stored.Empty() || !inv.Slots[invSlot].Empty() {
		return
	}
	inv.Set(invSlot, r.output(inv, stored))
	outcome.touchedInv(view, invSlot)
	if player.VisibleSlot(inv, invSlot) {
		outcome.Visible = true
	}
	r.take(view, inv, outcome)
}

// throw is mode 4: the whole offer drops, Ctrl+Q repeating until the inputs
// run out.
// vanilla: ResultContainer.removeItem, AbstractContainerMenu.doClick THROW
func (r *resultSlot) throw(view View, inv *player.Inventory, button int32, outcome *Outcome) {
	for {
		stored := r.offered(view, inv, outcome)
		if stored.Empty() {
			return
		}
		r.take(view, inv, outcome)
		outcome.throw(r.output(inv, stored))
		if button == 0 || r.once || r.sameItem && view.Menu[r.slot].ItemID != stored.ItemID {
			return
		}
	}
}
