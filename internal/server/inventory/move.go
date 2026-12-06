package inventory

import (
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func swapButtonSlot(button int32) (int, bool) {
	switch {
	case button >= 0 && button < player.HotbarSlots:
		return player.HotbarSlot + int(button), true
	case button == 40:
		return player.OffHandSlot, true
	}
	return 0, false
}

func hotbarSwap(view View, inv *player.Inventory, button, slot int32, creative bool, xpLevel int32, outcome *Outcome) {
	if r := view.resultSlotAt(slot); r != nil {
		r.swap(view, inv, button, outcome)
		return
	}
	if view.isResult(slot) {
		craftSwap(view, inv, button, outcome)
		return
	}
	invSlot, ok := swapButtonSlot(button)
	if !ok {
		return
	}
	windowSlotOfTarget, ok := view.windowSlotOfInv(invSlot)
	if ok && windowSlotOfTarget == slot {
		return
	}
	setTarget := func(stack protocol.ItemStack) {
		if ok {
			setStack(view, inv, windowSlotOfTarget, stack, outcome)
			return
		}
		inv.Set(invSlot, stack)
		outcome.Visible = true
	}
	swapped := view.Stack(inv, slot)
	hotbarStack := inv.Slots[invSlot]
	if !swapped.Empty() && boundArmour(view, inv, slot, creative) {
		return
	}
	if !view.placeable(slot, hotbarStack) {
		return
	}
	limit := view.slotLimit(slot, hotbarStack)
	if swapped.Empty() {
		if hotbarStack.Count <= limit {
			setStack(view, inv, slot, hotbarStack, outcome)
			setTarget(protocol.ItemStack{})
			return
		}
		in := hotbarStack
		in.Count = limit
		setStack(view, inv, slot, in, outcome)
		rest := hotbarStack
		rest.Count = hotbarStack.Count - limit
		setTarget(rest)
		return
	}
	if hotbarStack.Count <= limit {
		setStack(view, inv, slot, hotbarStack, outcome)
		setTarget(swapped)
		outcome.tookFurnaceResult(view, slot)
		return
	}
	in := hotbarStack
	in.Count = limit
	setStack(view, inv, slot, in, outcome)
	rest := hotbarStack
	rest.Count = hotbarStack.Count - limit
	setTarget(rest)
	outcome.tookFurnaceResult(view, slot)
	left, landed := inv.Add(swapped)
	for _, invSlot := range landed {
		outcome.touchedInv(view, invSlot)
		if player.VisibleSlot(inv, invSlot) {
			outcome.Visible = true
		}
	}
	if left > 0 {
		spill := swapped
		spill.Count = left
		outcome.throw(spill)
	}
}

func mayPickup(view View, inv *player.Inventory, slot int32, creative bool, xpLevel int32) bool {
	if boundArmour(view, inv, slot, creative) {
		return false
	}
	if !view.isAnvilResult(slot) {
		return true
	}
	return anvilMayPickup(anvilAnswer(view, inv, creative), creative, xpLevel)
}

func boundArmour(view View, inv *player.Inventory, slot int32, creative bool) bool {
	if creative {
		return false
	}
	if view.Kind == KindHorse && (slot == HorseSaddleSlot || slot == HorseArmorSlot) {
		return player.HasBindingCurse(view.Stack(inv, slot))
	}
	loc, index := view.resolve(slot)
	return loc == slotInv && index >= player.ArmorSlot && index < player.ArmorSlot+player.ArmorSlots &&
		player.HasBindingCurse(inv.Slots[index])
}

func collectStack(session *Session, view View, inv *player.Inventory, slot, button int32, creative bool, xpLevel int32, outcome *Outcome) {
	if session.Carried.Empty() {
		return
	}
	if clicked := view.Stack(inv, slot); !clicked.Empty() && mayPickup(view, inv, slot, creative, xpLevel) {
		return
	}
	order := make([]int32, 0, view.Slots())
	for s := range view.Slots() {
		order = append(order, int32(s))
	}
	if button == 1 {
		slices.Reverse(order)
	}
	for pass := range 2 {
		for _, s := range order {
			if view.Kind == KindMerchant {
				return
			}
			held := session.Carried
			if held.Count >= stackMax(held) {
				return
			}
			if s == slot || view.isResult(s) || view.isStonecutterResult(s) ||
				view.isSmithingResult(s) || view.isCartographyResult(s) ||
				view.isMerchantResult(s) {
				continue
			}
			if view.isAnvilResult(s) {
				anvilCollect(session, view, inv, creative, xpLevel, outcome)
				continue
			}
			if view.isGrindstoneResult(s) {
				grindstoneCollect(session, view, inv, outcome)
				continue
			}
			if view.isLoomResult(s) {
				loomCollect(session, view, inv, outcome)
				continue
			}
			stack := view.Stack(inv, s)
			if stack.Empty() || !sameStack(stack, held) {
				continue
			}
			if pass == 0 && stack.Count >= stackMax(stack) {
				continue
			}
			if boundArmour(view, inv, s, creative) {
				continue
			}
			take := min(stackMax(held)-held.Count, stack.Count)
			if take < stack.Count && !view.placeable(s, stack) {
				continue
			}
			session.Carried.Count += take
			left := stack
			left.Count = stack.Count - take
			if left.Count <= 0 {
				left = protocol.ItemStack{}
			}
			setStack(view, inv, s, left, outcome)
			outcome.tookFurnaceResult(view, s)
		}
	}
}

func quickMove(view View, inv *player.Inventory, slot int32, creative bool, xpLevel int32, outcome *Outcome) {
	if boundArmour(view, inv, slot, creative) {
		return
	}
	if r := view.resultSlotAt(slot); r != nil {
		r.shiftFromResult(view, inv, outcome)
		return
	}

	if view.isResult(slot) {
		shiftCraftFromResult(view, inv, outcome)
		return
	}

	for {
		stack := view.Stack(inv, slot)
		if stack.Empty() {
			return
		}
		if quickMoveStack(view, inv, slot, stack, outcome) {
			return
		}
		left := view.Stack(inv, slot)
		if left.Empty() || left.Count >= stack.Count || left.ItemID != stack.ItemID {
			return
		}
	}
}

func quickMoveStack(view View, inv *player.Inventory, slot int32, stack protocol.ItemStack, outcome *Outcome) (done bool) {
	invBase := view.InvBase()

	var targets []int32
	playersEnd := invBase + player.MainInvSlots
	if slot < invBase {
		if reversed, ok := containerReturnOrder(view.Kind, slot); ok {
			finishQuickMove(view, inv, slot, stack, playerSectionSlots(invBase, playersEnd), reversed, outcome)
			return
		}
	}
	switch view.Kind {
	case KindPlayer:
		switch {
		case slot < player.MainSlot || slot == player.OffHandSlot:
			targets = playerSectionSlots(player.MainSlot, playersEnd)
		case slot < player.HotbarSlot:
			targets = playerSectionSlots(player.HotbarSlot, playersEnd)
		default:
			targets = playerSectionSlots(player.MainSlot, player.HotbarSlot)
		}
		if slot >= player.MainSlot {
			if worn, ok := armorSlotFor(stack); ok {
				if view.Stack(inv, worn).Empty() && view.placeable(worn, stack) {
					targets = []int32{worn}
				} else {
					targets = append([]int32{worn}, targets...)
				}
			}
		}

	case KindCrafting:
		var grid []int32
		for s := craftingTableGrid; s < craftingTableGrid+CraftingGridCells; s++ {
			grid = append(grid, int32(s))
		}
		left := moveIntoStacks(view, inv, stack, grid, false, outcome)
		if left.Count < stack.Count {
			setStack(view, inv, slot, left, outcome)
			return
		}
		targets = playerInventorySwap(invBase, slot)

	case KindCrafter:
		for s := range CraftingGridCells {
			targets = append(targets, int32(s))
		}

	case KindBrewingStand:
		switch {
		case IsBrewingFuel(stack):
			filled := view.Stack(inv, 4)
			if (filled.Empty() || sameStack(filled, stack)) &&
				filled.Count < stackMax(stack) {
				targets = []int32{4}
				done = true
			} else if isBrewingIngredient(registry.Item(stack.ItemID)) {
				targets = []int32{3}
			}
		case isBrewingIngredient(registry.Item(stack.ItemID)):
			targets = []int32{3}
		case isPotionBottle(stack):
			targets = []int32{0, 1, 2}
		default:
			targets = playerInventorySwap(invBase, slot)
		}

	case KindChest, KindBarrel, KindShulker, KindEnderChest,
		KindDispenser, KindDropper, KindHopper, KindDoubleChest, KindMenu:
		targets = playerSectionSlots(0, invBase)

	case KindFurnace, KindBlastFurnace, KindSmoker:
		if registry.CookingMatch(recipeKind(view.Kind), stack) != nil {
			targets = []int32{0}
		} else if IsCookingFuel(stack) {
			targets = []int32{1}
		} else {
			targets = playerInventorySwap(invBase, slot)
		}

	case KindEnchant:
		if isLapis(stack) {
			targets = []int32{1}
		} else {
			if view.Stack(inv, 0).Empty() && view.placeable(0, stack) {
				one := stack
				one.Count = 1
				setStack(view, inv, 0, one, outcome)
				stack.Count--
			}
			if stack.Count <= 0 {
				stack = protocol.ItemStack{}
			}
			setStack(view, inv, slot, stack, outcome)
			return
		}

	case KindHorse:

		switch {
		case view.Stack(inv, HorseArmorSlot).Empty() && view.placeable(HorseArmorSlot, stack):
			targets = []int32{HorseArmorSlot}
		case view.Stack(inv, HorseSaddleSlot).Empty() && view.placeable(HorseSaddleSlot, stack):
			targets = []int32{HorseSaddleSlot}
		default:
			if view.Columns > 0 {
				left := moveIntoStacks(view, inv, stack, playerSectionSlots(HorseBaseSlots, invBase), false, outcome)
				if left.Count < stack.Count {
					setStack(view, inv, slot, left, outcome)
					return
				}
			}
			targets = playerInventorySwap(invBase, slot)
		}

	case KindAnvil:
		targets = []int32{0, 1}

	case KindStonecutter:
		if stonecutterAccepts(stack) {
			targets = []int32{0}
		} else {
			targets = playerInventorySwap(invBase, slot)
		}

	case KindSmithing:
		if smithingAccepts(view, inv, stack) {
			targets = []int32{0, 1, 2}
		} else {
			targets = playerInventorySwap(invBase, slot)
		}

	case KindGrindstone:
		if view.Stack(inv, 0).Empty() || view.Stack(inv, 1).Empty() {
			targets = []int32{0, 1}
		} else {
			targets = playerInventorySwap(invBase, slot)
		}

	case KindCartography:
		switch {
		case isCartographyMap(stack):
			targets = []int32{0}
		case isCartographyAddition(stack):
			targets = []int32{1}
		default:
			targets = playerInventorySwap(invBase, slot)
		}

	case KindLoom:
		switch {
		case isLoomBanner(stack):
			targets = []int32{0}
		case isLoomDye(stack):
			targets = []int32{1}
		case isLoomPatternItem(stack):
			targets = []int32{2}
		default:
			targets = playerInventorySwap(invBase, slot)
		}

	case KindMerchant:
		targets = playerInventorySwap(invBase, slot)

	case KindBeacon:
		if view.Stack(inv, 0).Empty() && view.placeable(0, stack) && stack.Count == 1 {
			targets = []int32{0}
		} else {
			targets = playerInventorySwap(invBase, slot)
		}
	}

	finishQuickMove(view, inv, slot, stack, targets, false, outcome)
	return done
}

func containerReturnOrder(kind Kind, slot int32) (reversed, ok bool) {
	switch kind {
	case KindChest, KindBarrel, KindShulker, KindEnderChest, KindDispenser, KindDropper,
		KindHopper, KindDoubleChest, KindMenu, KindCrafter, KindBrewingStand, KindEnchant, KindHorse, KindBeacon:
		return true, true
	case KindFurnace, KindBlastFurnace, KindSmoker:
		return slot == furnaceResultSlot, true
	case KindCrafting, KindAnvil, KindStonecutter, KindSmithing, KindGrindstone,
		KindCartography, KindLoom, KindMerchant:
		return false, true
	}
	return false, false
}

func finishQuickMove(view View, inv *player.Inventory, slot int32, stack protocol.ItemStack, targets []int32, reversed bool, outcome *Outcome) {
	left := moveIntoStacks(view, inv, stack, targets, reversed, outcome)
	setStack(view, inv, slot, left, outcome)
	if left.Count < stack.Count {
		outcome.tookFurnaceResult(view, slot)
	}
}

func playerSectionSlots(from, to int32) []int32 {
	slots := make([]int32, 0, to-from)
	for s := from; s < to; s++ {
		slots = append(slots, s)
	}
	return slots
}

func playerInventorySwap(invBase, slot int32) []int32 {
	mainEnd := invBase + player.MainInvSlots - player.HotbarSlots
	if slot < mainEnd {
		return playerSectionSlots(mainEnd, invBase+player.MainInvSlots)
	}
	return playerSectionSlots(invBase, mainEnd)
}

func moveIntoStacks(view View, inv *player.Inventory, stack protocol.ItemStack, targets []int32, reversed bool, outcome *Outcome) protocol.ItemStack {
	order := targets
	if reversed {
		order = slices.Clone(targets)
		slices.Reverse(order)
	}
	for _, slot := range order {
		if stack.Count <= 0 {
			break
		}
		inSlot := view.Stack(inv, slot)
		limit := view.slotLimit(slot, stack)
		if inSlot.Empty() || !sameStack(inSlot, stack) ||
			inSlot.Count >= limit || !view.placeable(slot, stack) {
			continue
		}
		n := min(limit-inSlot.Count, stack.Count)
		inSlot.Count += n
		setStack(view, inv, slot, inSlot, outcome)
		stack.Count -= n
	}
	emptyOrder := order
	for _, slot := range emptyOrder {
		if stack.Count <= 0 {
			break
		}
		if !view.Stack(inv, slot).Empty() || !view.placeable(slot, stack) {
			continue
		}
		in := stack
		in.Count = min(view.slotLimit(slot, stack), stack.Count)
		setStack(view, inv, slot, in, outcome)
		stack.Count -= in.Count
	}
	return stack
}
