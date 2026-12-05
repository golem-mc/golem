package inventory

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
)

type resultSlot struct {
	slot     int32
	offer    func(View, *player.Inventory, *Outcome) protocol.ItemStack
	output   func(*player.Inventory, protocol.ItemStack) protocol.ItemStack
	take     func(View, *player.Inventory, *Outcome)
	once     bool
	loseRest bool
	sameItem bool
}

func (r *resultSlot) offered(view View, inv *player.Inventory, outcome *Outcome) protocol.ItemStack {
	if r.offer == nil {
		return view.Menu[r.slot]
	}
	return r.offer(view, inv, outcome)
}

func (r *resultSlot) fromResult(s *Session, view View, inv *player.Inventory, outcome *Outcome) {
	stored := r.offered(view, inv, outcome)
	given := stored
	if s.Carried.Empty() && !stored.Empty() {
		given = r.output(inv, stored)
	}
	if !takeResult(s, stored, given) {
		return
	}
	r.take(view, inv, outcome)
}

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
