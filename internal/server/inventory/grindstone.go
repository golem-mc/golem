package inventory

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

func grindable(stack protocol.ItemStack) bool {
	return registry.StackDamageable(stack) ||
		len(stack.Enchantments) > 0 || len(stack.StoredEnchantments) > 0
}

func grindstoneTake(view View, inv *player.Inventory, outcome *Outcome) {
	outcome.GrindstoneWorth += rules.GrindstoneWorth(view.Stack(inv, 0)) +
		rules.GrindstoneWorth(view.Stack(inv, 1))
	view.Menu[GrindstoneResultSlot] = protocol.ItemStack{}
	outcome.touched(GrindstoneResultSlot)
	setStack(view, inv, 0, protocol.ItemStack{}, outcome)
	setStack(view, inv, 1, protocol.ItemStack{}, outcome)
	outcome.GrindstoneTaken = true
}

var grindstoneResultSlot = resultSlot{slot: GrindstoneResultSlot, output: identityStack, take: grindstoneTake, once: true, loseRest: true}

func grindstoneCollect(s *Session, view View, inv *player.Inventory, outcome *Outcome) {
	held := s.Carried
	if held.Empty() {
		return
	}
	result := view.Menu[GrindstoneResultSlot]
	if !sameStack(held, result) {
		return
	}
	if stackMax(held)-held.Count < result.Count {
		return
	}
	held.Count += result.Count
	s.Carried = held
	grindstoneTake(view, inv, outcome)
}

func RecomputeGrindstone(menu []protocol.ItemStack, force bool) (stored bool) {
	result := rules.GrindstoneCombine(menu[0], menu[1])
	if force || !result.Equal(menu[GrindstoneResultSlot]) {
		menu[GrindstoneResultSlot] = result
		return true
	}
	return false
}
