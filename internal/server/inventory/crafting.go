package inventory

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func craftResultOf(view View, inv *player.Inventory) protocol.ItemStack {
	cells, width, ok := view.gridOf(inv)
	if !ok {
		return protocol.ItemStack{}
	}
	if view.Kind == KindCrafter {
		return registry.CraftResult(cells, width)
	}
	_, result := inv.CraftMatch(cells, width)
	return result
}

func craftFromResult(session *Session, view View, inv *player.Inventory, button int32, outcome *Outcome) {
	if view.Kind == KindCrafter {
		return
	}
	cells, width, ok := view.gridOf(inv)
	if !ok {
		return
	}

	id, result := inv.CraftMatch(cells, width)
	if result.Empty() {
		return
	}
	held := session.Carried
	wasEmpty := held.Empty()
	switch {
	case held.Empty():
		result = inv.TakeCraft(result)
		session.Carried = result
	case sameStack(held, result) && held.Count+result.Count <= registry.StackMaxStackSize(result):
		session.Carried.Count += result.Count
	default:
		return
	}
	counted := result
	if button == 1 && wasEmpty {
		counted.Count = (result.Count + 1) / 2
	}
	outcome.Crafted = append(outcome.Crafted, counted)
	consumeGrid(view, inv, cells, id, outcome)
}

func craftSwap(view View, inv *player.Inventory, button int32, outcome *Outcome) {
	if view.Kind == KindCrafter {
		return
	}
	invSlot, ok := swapButtonSlot(button)
	if !ok {
		return
	}
	if !inv.Slots[invSlot].Empty() {
		return
	}
	cells, width, ok := view.gridOf(inv)
	if !ok {
		return
	}
	id, result := inv.CraftMatch(cells, width)
	if result.Empty() {
		return
	}
	result = inv.TakeCraft(result)
	inv.Set(invSlot, result)
	outcome.touchedInv(view, invSlot)
	if player.VisibleSlot(inv, invSlot) {
		outcome.Visible = true
	}
	outcome.Crafted = append(outcome.Crafted, result)
	consumeGrid(view, inv, cells, id, outcome)
}

func shiftCraftFromResult(view View, inv *player.Inventory, outcome *Outcome) {
	if view.Kind == KindCrafter {
		return
	}
	cells, width, ok := view.gridOf(inv)
	if !ok {
		return
	}
	base := view.InvBase()
	targets := playerSectionSlots(base, base+player.MainInvSlots)
	for {
		id, result := inv.CraftMatch(cells, width)
		if result.Empty() {
			return
		}
		result = inv.TakeCraft(result)
		left := moveIntoStacks(view, inv, result, targets, true, outcome)
		if left.Count == result.Count {
			return
		}
		moved := result
		moved.Count -= left.Count
		outcome.Crafted = append(outcome.Crafted, moved)
		consumeGrid(view, inv, cells, id, outcome)
		if left.Count > 0 {
			outcome.Dropped = append(outcome.Dropped, left)
		}
		_, next := inv.CraftMatch(cells, width)
		if next.Empty() || next.ItemID != result.ItemID {
			return
		}
	}
}

func consumeGrid(view View, inv *player.Inventory, cells []protocol.ItemStack, id string, outcome *Outcome) {
	if id != "" {
		outcome.Recipes = append(outcome.Recipes, newRecipeCraft(id, cells))
	}
	remainders := registry.CraftRemainders(cells)
	for i := range cells {
		if cells[i].Empty() {
			continue
		}
		cells[i].Count--
		if cells[i].Count <= 0 {
			cells[i] = protocol.ItemStack{}
		}
		remainder := remainders[i]
		if remainder.Empty() {
			continue
		}
		if cells[i].Empty() {
			cells[i] = remainder
			continue
		}
		if cells[i].Same(remainder) {
			cells[i].Count += remainder.Count
			continue
		}
		left, landed := inv.Add(remainder)
		for _, invSlot := range landed {
			outcome.touchedInv(view, invSlot)
			if player.VisibleSlot(inv, invSlot) {
				outcome.Visible = true
			}
		}
		if left > 0 {
			spill := remainder
			spill.Count = left
			outcome.Dropped = append(outcome.Dropped, spill)
		}
	}
	from, slots := int32(playerCraftingGrid), int32(playerGridSlots)
	if view.Kind == KindCrafting {
		from, slots = craftingTableGrid, CraftingGridCells
	}
	for slot := from; slot < from+slots; slot++ {
		outcome.touched(slot)
	}
	outcome.touched(0)
}
