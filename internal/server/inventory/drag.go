package inventory

import (
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
)

const (
	dragSplit  = 0
	dragSingle = 1
	dragFill   = 2
)

func (s *Session) BeginDrag(button int32, creative bool) {
	if s.Carried.Empty() {
		return
	}
	kind := button >> 2 & 3
	if kind == dragFill && !creative {
		return
	}
	s.dragging = true
	s.dragType = kind
	s.dragSlots = nil
}

func (s *Session) MarkDrag(view View, inv *player.Inventory, slot int32) {
	if !s.dragging || slot < 0 || slot >= view.Slots() {
		return
	}
	if slices.Contains(s.dragSlots, slot) {
		return
	}
	held := s.Carried
	inSlot := view.Stack(inv, slot)
	takes := inSlot.Empty() || sameStack(inSlot, held)
	if !takes || !view.placeable(slot, held) {
		return
	}
	if s.dragType != dragFill && held.Count <= int32(len(s.dragSlots)) {
		return
	}
	s.dragSlots = append(s.dragSlots, slot)
}

func (s *Session) CancelDrag() {
	s.dragging = false
}

func (s *Session) EndDrag(view View, inv *player.Inventory, creative bool, xpLevel int32, outcome *Outcome) bool {
	if !s.dragging {
		return false
	}
	if len(s.dragSlots) == 1 {
		s.dragging = false
		if s.dragType != dragFill {
			clickPickup(s, view, inv, s.dragType, s.dragSlots[0], creative, xpLevel, outcome)
		}
		return true
	}
	s.finishDrag(view, inv, outcome)
	s.dragging = false
	return true
}

type DragPlan struct {
	Slots  []int32
	Stacks []protocol.ItemStack
	Held   protocol.ItemStack
	Right  bool
}

func (s *Session) PlanDrag(view View, inv *player.Inventory) *DragPlan {
	if !s.dragging || len(s.dragSlots) < 2 || s.Carried.Empty() {
		return nil
	}
	held := s.Carried
	marks := int32(len(s.dragSlots))
	carried := held.Count
	share := int32(1)
	switch s.dragType {
	case dragSplit:
		share = carried / marks
	case dragFill:
		share = stackMax(held)
	}
	plan := &DragPlan{Right: s.dragType == dragSingle}
	for _, slot := range s.dragSlots {
		inSlot := view.Stack(inv, slot)
		if (!inSlot.Empty() && !sameStack(inSlot, held)) ||
			!view.placeable(slot, held) || (s.dragType != dragFill && carried < marks) {
			continue
		}
		n := min(share+inSlot.Count, view.slotLimit(slot, held)) - inSlot.Count
		if n <= 0 {
			continue
		}
		split := held
		split.Count = inSlot.Count + n
		plan.Slots = append(plan.Slots, slot)
		plan.Stacks = append(plan.Stacks, split)
		held.Count -= n
	}
	plan.Held = held
	if held.Count <= 0 {
		plan.Held = protocol.ItemStack{}
	}
	return plan
}

func (s *Session) finishDrag(view View, inv *player.Inventory, outcome *Outcome) {
	plan := s.PlanDrag(view, inv)
	if plan == nil {
		return
	}
	if s.DragEdit != nil {
		plan, s.DragEdit = s.DragEdit, nil
	}
	for i, slot := range plan.Slots {
		setStack(view, inv, slot, plan.Stacks[i], outcome)
	}
	s.Carried = plan.Held
}
