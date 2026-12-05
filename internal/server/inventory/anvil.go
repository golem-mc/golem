package inventory

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
)

func anvilAnswer(view View, inv *player.Inventory, creative bool) rules.AnvilAnswer {
	return rules.AnvilCombine(view.Stack(inv, 0), view.Stack(inv, 1), view.AnvilName, creative)
}

func anvilMayPickup(answer rules.AnvilAnswer, creative bool, xpLevel int32) bool {
	return answer.Cost > 0 && (creative || xpLevel >= answer.Cost)
}

func anvilTake(view View, inv *player.Inventory, answer rules.AnvilAnswer, outcome *Outcome) {
	setStack(view, inv, 0, protocol.ItemStack{}, outcome)
	setStack(view, inv, 1, rules.AnvilTake(view.Stack(inv, 1), answer), outcome)
	outcome.AnvilTaken = true
	outcome.AnvilCost = answer.Cost
}

var anvilResultSlot = resultSlot{
	slot: AnvilResultSlot,
	offer: func(view View, inv *player.Inventory, outcome *Outcome) protocol.ItemStack {
		answer := anvilAnswer(view, inv, outcome.creative)
		if !anvilMayPickup(answer, outcome.creative, outcome.xpLevel) {
			return protocol.ItemStack{}
		}
		return answer.Result
	},
	output: identityStack,
	take: func(view View, inv *player.Inventory, outcome *Outcome) {
		anvilTake(view, inv, anvilAnswer(view, inv, outcome.creative), outcome)
	},
	once:     true,
	loseRest: true,
}

func anvilCollect(session *Session, view View, inv *player.Inventory, creative bool, xpLevel int32, outcome *Outcome) {
	held := session.Carried
	if held.Empty() {
		return
	}
	answer := anvilAnswer(view, inv, creative)
	if !anvilMayPickup(answer, creative, xpLevel) {
		return
	}
	result := view.Stack(inv, AnvilResultSlot)
	if !sameStack(held, result) {
		return
	}
	if stackMax(held)-held.Count < result.Count {
		return
	}
	anvilTake(view, inv, answer, outcome)
	held.Count += result.Count
	session.Carried = held
}

func RecomputeAnvil(menu []protocol.ItemStack, name string, creative, force bool) (cost int32, stored bool) {
	answer := rules.AnvilCombine(menu[0], menu[1], name, creative)
	if force || !answer.Result.Equal(menu[2]) {
		menu[2] = answer.Result
		return answer.Cost, true
	}
	return answer.Cost, false
}
