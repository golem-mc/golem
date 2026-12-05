package inventory

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

type Cost struct {
	ItemID int32
	Count  int32
	Water  bool
}

var waterPotion = registry.MustPotion("minecraft:water")

func (c Cost) matches(s protocol.ItemStack) bool {
	if s.Empty() || s.ItemID != c.ItemID {
		return false
	}
	if !c.Water {
		return true
	}
	contents, ok := s.PotionContentsOf()
	return ok && contents.Potion == waterPotion && contents.CustomColor == nil &&
		len(contents.CustomEffects) == 0 && contents.CustomName == nil
}

func (c Cost) PutPredicate(b *protocol.Buffer) {
	if !c.Water {
		b.PutVarInt(0)
		return
	}
	b.PutVarInt(1)
	b.PutVarInt(protocol.DataComponentPotionContents)
	b.PutPotionContents(protocol.PotionContents{Potion: waterPotion})
}

type Offer struct {
	CostA, CostB    Cost
	Result          protocol.ItemStack
	Uses, MaxUses   int32
	XP              int32
	SpecialPrice    int32
	Demand          int32
	PriceMultiplier float32
	RewardExp       bool
}

func (o Offer) HasCostB() bool { return o.CostB.Count > 0 }

func (o Offer) PricedCountA() int32 {
	base := o.CostA.Count
	demand := max(0, int32(math.Floor(float64(float32(base*o.Demand)*o.PriceMultiplier))))
	return min(max(base+demand+o.SpecialPrice, 1), registry.MaxStackSize(o.CostA.ItemID))
}

func ReputationDiscount(offers []Offer, reputation int) {
	for i := range offers {
		offers[i].SpecialPrice -= int32(math.Floor(float64(float32(reputation) * offers[i].PriceMultiplier)))
	}
}

func HeroDiscount(offers []Offer, amplifier int32) {
	modifier := 0.3 + 0.0625*float64(amplifier)
	for i := range offers {
		offers[i].SpecialPrice -= max(int32(math.Floor(modifier*float64(offers[i].CostA.Count))), 1)
	}
}

func (o Offer) OutOfStock() bool { return o.Uses >= o.MaxUses }

func (o Offer) satisfiedBy(a, b protocol.ItemStack) bool {
	if !o.CostA.matches(a) || a.Count < o.PricedCountA() {
		return false
	}
	if o.HasCostB() {
		return o.CostB.matches(b) && b.Count >= o.CostB.Count
	}
	return b.Empty()
}

func (o Offer) take(a, b *protocol.ItemStack) bool {
	if !o.satisfiedBy(*a, *b) {
		return false
	}
	a.Count -= o.PricedCountA()
	if o.HasCostB() {
		b.Count -= o.CostB.Count
	}
	return true
}

func recipeFor(offers []Offer, a, b protocol.ItemStack, hint int32) int {
	if hint > 0 && int(hint) < len(offers) {
		if offers[hint].satisfiedBy(a, b) {
			return int(hint)
		}
		return -1
	}
	for i := range offers {
		if offers[i].satisfiedBy(a, b) {
			return i
		}
	}
	return -1
}

func activeOffer(menu []protocol.ItemStack, offers []Offer, hint int32) (index int, ok bool) {
	a, b := menu[0], menu[1]
	if a.Empty() {
		a, b = menu[1], protocol.ItemStack{}
	}
	if a.Empty() {
		return -1, false
	}
	if i := recipeFor(offers, a, b, hint); i >= 0 && !offers[i].OutOfStock() {
		return i, true
	}
	if i := recipeFor(offers, b, a, hint); i >= 0 && !offers[i].OutOfStock() {
		return i, true
	}
	return -1, false
}

func RecomputeMerchant(menu []protocol.ItemStack, offers []Offer, hint int32) (stored bool) {
	var result protocol.ItemStack
	if menu[0].Empty() && menu[1].Empty() {
	} else if len(offers) == 0 {
		return false
	} else if i, ok := activeOffer(menu, offers, hint); ok {
		result = offers[i].Result
	}
	if result.Equal(menu[MerchantResultSlot]) {
		return false
	}
	menu[MerchantResultSlot] = result
	return true
}

func merchantTake(view View, inv *player.Inventory, outcome *Outcome) {
	i, ok := activeOffer(view.Menu, view.Offers, view.Hint)
	if result := view.Menu[MerchantResultSlot]; !result.Empty() {
		outcome.Crafted = append(outcome.Crafted, result)
	}
	view.Menu[MerchantResultSlot] = protocol.ItemStack{}
	outcome.touched(MerchantResultSlot)
	if ok {
		offer := &view.Offers[i]
		a, b := view.Menu[0], view.Menu[1]
		if offer.take(&a, &b) || offer.take(&b, &a) {
			offer.Uses++
			outcome.MerchantTraded = append(outcome.MerchantTraded, *offer)
			setStack(view, inv, 0, nonEmpty(a), outcome)
			setStack(view, inv, 1, nonEmpty(b), outcome)
		}
	}
	outcome.MerchantUpdated = true
	RecomputeMerchant(view.Menu, view.Offers, view.Hint)
}

func nonEmpty(s protocol.ItemStack) protocol.ItemStack {
	if s.Empty() {
		return protocol.ItemStack{}
	}
	return s
}

var merchantResultSlot = resultSlot{slot: MerchantResultSlot, output: identityStack, take: merchantTake, loseRest: true, sameItem: true}

func SelectTrade(view View, inv *player.Inventory, index int32, outcome *Outcome) {
	if index < 0 || int(index) >= len(view.Offers) {
		return
	}
	base := view.Kind.Layout().InvBase
	targets := playerSectionSlots(base, base+player.MainInvSlots)
	for slot := range int32(2) {
		old := view.Stack(inv, slot)
		if old.Empty() {
			continue
		}
		left := moveIntoStacks(view, inv, old, targets, true, outcome)
		if left.Count == old.Count {
			return
		}
		setStack(view, inv, slot, nonEmpty(left), outcome)
	}
	if !view.Stack(inv, 0).Empty() || !view.Stack(inv, 1).Empty() {
		return
	}
	offer := view.Offers[index]
	moveToPayment(view, inv, 0, offer.CostA, outcome)
	if offer.HasCostB() {
		moveToPayment(view, inv, 1, offer.CostB, outcome)
	}
}

func moveToPayment(view View, inv *player.Inventory, payment int32, cost Cost, outcome *Outcome) {
	base := view.Kind.Layout().InvBase
	for slot := base; slot < base+player.MainInvSlots; slot++ {
		have := view.Stack(inv, slot)
		if !cost.matches(have) {
			continue
		}
		current := view.Stack(inv, payment)
		if !current.Empty() && !sameStack(have, current) {
			continue
		}
		limit := stackMax(have)
		moved := min(limit-current.Count, have.Count)
		paid := have
		paid.Count = current.Count + moved
		have.Count -= moved
		setStack(view, inv, slot, nonEmpty(have), outcome)
		setStack(view, inv, payment, paid, outcome)
		if paid.Count >= limit {
			break
		}
	}
}
