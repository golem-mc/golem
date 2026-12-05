package inventory

import (
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
)

type Window struct {
	Grid [CraftingGridCells]protocol.ItemStack
	Menu [4]protocol.ItemStack

	Offers []Offer
	Hint   int32

	Rename   string
	SentCost int32
	Cost     int32

	Recipe      int32
	SentRecipe  int32
	RecipeInput int32

	LoomSelected     int32
	SentLoomSelected int32
	LoomPatterns     []int32

	SmithingError     int32
	SentSmithingError int32

	Props     [protocol.EnchantPropertyCount]int32
	SentProps [protocol.EnchantPropertyCount]int32

	SentBeacon [protocol.BeaconPropertyCount]int32

	SentCrafter [protocol.CrafterPropertyTriggered + 1]int32

	Sent []protocol.ItemStack
}

func (w *Window) SetSent(slot int32, stack protocol.ItemStack) {
	if slot < 0 || int(slot) >= len(w.Sent) {
		return
	}
	w.Sent[slot] = stack
}

func (w *Window) View(kind Kind, id int32) View {
	view := View{Kind: kind, ID: id}
	switch kind {
	case KindCrafting:
		view.Grid = w.Grid[:]
	case KindAnvil:
		view.Menu = w.Menu[:]
		view.AnvilName = w.Rename
	case KindStonecutter:
		view.Menu = w.Menu[:]
		if recipe, ok := stonecutterRecipe(w.Menu[0].ItemID, w.Recipe); ok {
			view.StonecutterRecipe = recipe.ID
		}
	case KindEnchant, KindBeacon, KindSmithing, KindGrindstone, KindCartography:
		view.Menu = w.Menu[:]
	case KindLoom:
		view.Menu = w.Menu[:]
		view.Loom = w
	case KindMerchant:
		view.Menu = w.Menu[:]
		view.Offers = w.Offers
		view.Hint = w.Hint
	}
	return view
}

func (w *Window) SlotsChanged(kind Kind, inv *player.Inventory, outcome *Outcome, creative bool) (enchant bool) {
	announced := func(slots ...int32) bool {
		for _, slot := range slots {
			if slices.Contains(outcome.Announce, slot) {
				return true
			}
		}
		return false
	}
	switch kind {
	case KindAnvil:
		if outcome.AnvilTaken || announced(0, 1) {
			var stored bool
			w.Cost, stored = RecomputeAnvil(w.Menu[:], w.Rename, creative, outcome.AnvilTaken)
			if stored {
				outcome.Announce = append(outcome.Announce, AnvilResultSlot)
			}
		}
	case KindStonecutter:
		if announced(0) {
			w.stonecutterInputChanged(outcome)
		}
	case KindSmithing:
		if announced(0, 1, 2) {
			w.smithingInputsChanged(outcome)
		}
	case KindEnchant:
		return announced(0, 1)
	case KindGrindstone:
		if announced(0, 1) && RecomputeGrindstone(w.Menu[:], outcome.GrindstoneTaken) {
			outcome.Announce = append(outcome.Announce, GrindstoneResultSlot)
		}
	case KindCartography:
		if announced(0, 1) && RecomputeCartography(w.Menu[:], inv.MapState) {
			outcome.Announce = append(outcome.Announce, CartographyResultSlot)
		}
	case KindLoom:
		if announced(0, 1, 2) {
			w.loomInputsChanged(outcome)
		}
	case KindMerchant:
		if announced(0, 1) {
			outcome.MerchantUpdated = true
			if RecomputeMerchant(w.Menu[:], w.Offers, w.Hint) {
				outcome.Announce = append(outcome.Announce, MerchantResultSlot)
			}
		}
	}
	return false
}

func (w *Window) stonecutterInputChanged(outcome *Outcome) {
	item := w.Menu[0].ItemID
	if item == w.RecipeInput {
		return
	}
	w.RecipeInput = item
	w.Recipe = -1
	if !w.Menu[StonecutterResultSlot].Empty() {
		w.Menu[StonecutterResultSlot] = protocol.ItemStack{}
		outcome.Announce = append(outcome.Announce, StonecutterResultSlot)
	}
}

func (w *Window) smithingInputsChanged(outcome *Outcome) {
	if RecomputeSmithing(w.Menu[:]) {
		outcome.Announce = append(outcome.Announce, SmithingResultSlot)
	}
	w.SmithingError = 0
	if !w.Menu[0].Empty() && !w.Menu[1].Empty() && !w.Menu[2].Empty() &&
		w.Menu[SmithingResultSlot].Empty() {
		w.SmithingError = 1
	}
}

func (w *Window) PickStonecutter(button int32) (protocol.ItemStack, bool) {
	if w.Recipe == button {
		return protocol.ItemStack{}, false
	}
	recipe, ok := StonecutterResult(w.Menu[0].ItemID, button)
	if !ok {
		return protocol.ItemStack{}, false
	}
	w.Recipe = button
	w.Menu[StonecutterResultSlot] = recipe
	return recipe, true
}

func (w *Window) SetRename(name string, creative bool) {
	w.Rename = name
	w.Cost, _ = RecomputeAnvil(w.Menu[:], w.Rename, creative, true)
}

func (w *Window) AnvilCostMoved() (int32, bool) {
	return moved(w.Cost, &w.SentCost)
}

func (w *Window) StonecutterSelectionMoved() (int32, bool) {
	return moved(w.Recipe, &w.SentRecipe)
}

func (w *Window) LoomSelectionMoved() (int32, bool) {
	return moved(w.LoomSelected, &w.SentLoomSelected)
}

func (w *Window) SmithingErrorMoved() (int32, bool) {
	return moved(w.SmithingError, &w.SentSmithingError)
}

func moved(value int32, sent *int32) (int32, bool) {
	if value == *sent {
		return value, false
	}
	*sent = value
	return value, true
}

type SlotClaim struct {
	Slot       int32
	Claim      protocol.HashedSlot
	Comparable bool
}

func Corrections(claims []SlotClaim, announce []int32, slots int32, stack func(int32) protocol.ItemStack) map[int32]protocol.ItemStack {
	claims = slices.Clone(claims)
	out := make(map[int32]protocol.ItemStack)
	for _, claimed := range claims {
		if claimed.Slot < 0 {
			continue
		}
		out[claimed.Slot] = stack(claimed.Slot)
	}
	for _, announced := range announce {
		if announced >= 0 && announced < slots {
			out[announced] = stack(announced)
		}
	}
	for i := range claims {
		if claims[i].Slot >= 0 && slices.Contains(announce, claims[i].Slot) {
			claims[i].Slot = -1
		}
	}
	for _, claimed := range claims {
		if claimed.Slot < 0 {
			continue
		}
		if claimed.Comparable && claimed.Claim.Matches(out[claimed.Slot]) {
			delete(out, claimed.Slot)
			continue
		}
		out[claimed.Slot] = stack(claimed.Slot)
	}
	return out
}
