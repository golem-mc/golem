package inventory

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

type Session struct {
	Carried protocol.ItemStack

	DragEdit *DragPlan

	dragging  bool
	dragType  int32
	dragSlots []int32

	selectedBundleSlot  int32
	selectedBundleIndex int32

	nextWindowID int32
}

func (s *Session) OpenWindow() int32 {
	s.ClearBundleSelection()
	s.nextWindowID = s.nextWindowID%100 + 1
	return s.nextWindowID
}

func (s *Session) SelectBundle(slot, index, entries int32) {
	if s.selectedBundleSlot == slot && s.selectedBundleIndex == index {
		s.ClearBundleSelection()
		return
	}
	if index < 0 || index >= entries {
		s.clearBundleSelectionAt(slot)
		return
	}
	s.selectedBundleSlot = slot
	s.selectedBundleIndex = index
}

func (s *Session) ClearBundleSelection() {
	s.selectedBundleSlot = -1
	s.selectedBundleIndex = -1
}

func (s *Session) clearBundleSelectionAt(slot int32) {
	if s.selectedBundleSlot == slot {
		s.ClearBundleSelection()
	}
}

func (s *Session) bundleRemoveIndex(slot int32, items []protocol.ItemStack) int {
	if s.selectedBundleSlot == slot &&
		s.selectedBundleIndex >= 0 && int(s.selectedBundleIndex) < len(items) {
		return int(s.selectedBundleIndex)
	}
	return 0
}

type Outcome struct {
	creative bool
	xpLevel  int32

	BundleSounds []registry.Sound

	Announce []int32

	EntitySlots []int32

	Carried protocol.ItemStack

	Dropped []protocol.ItemStack

	Thrown []int

	Crafted []protocol.ItemStack

	Recipes []RecipeCraft

	Visible bool

	ResultTaken bool

	AnvilTaken bool

	AnvilCost int32

	StonecutterTaken bool

	SmithingTaken bool

	GrindstoneTaken bool

	GrindstoneWorth int

	CartographyTaken bool

	LoomTaken bool

	MerchantTraded  []Offer
	MerchantUpdated bool
	BrewedPotions   []int32
	replaced        protocol.ItemStack
}

func (o *Outcome) touched(slots ...int32) {
	o.Announce = append(o.Announce, slots...)
}

func (o *Outcome) touchedInv(v View, invSlot int) {
	if slot, ok := v.windowSlotOfInv(invSlot); ok {
		o.Announce = append(o.Announce, slot)
	}
}

func (o *Outcome) tookFurnaceResult(view View, slot int32) {
	if view.Kind == KindBrewingStand && slot < brewingBottleSlots {
		if contents, ok := o.replaced.PotionContentsOf(); ok {
			o.BrewedPotions = append(o.BrewedPotions, contents.Potion)
		}
		o.replaced = protocol.ItemStack{}
	}
	if view.Kind.Cooking() && slot == furnaceResultSlot {
		o.ResultTaken = true
	}
}

func (o *Outcome) throw(stack protocol.ItemStack) {
	o.Thrown = append(o.Thrown, len(o.Dropped))
	o.Dropped = append(o.Dropped, stack)
}

type RecipeCraft struct {
	ID          string
	Ingredients []protocol.ItemStack
}

func newRecipeCraft(id string, cells []protocol.ItemStack) RecipeCraft {
	craft := RecipeCraft{ID: id}
	for _, cell := range cells {
		if !cell.Empty() {
			craft.Ingredients = append(craft.Ingredients, cell)
		}
	}
	return craft
}
