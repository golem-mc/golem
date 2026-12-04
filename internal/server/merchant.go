package server

import (
	"maps"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/inventory"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
)

type merchant struct {
	title protocol.Text

	ent        *mobEntity
	offers     []inventory.Offer
	level, xp  int32
	regular    bool
	canRestock bool

	// Run persist and release outside the inventory lock. Both take the owner's lock.
	persist func(offers, traded []inventory.Offer)
	// tradeUpdated takes the owner's lock.
	tradeUpdated func(valid bool)
	release      func()
	// refresh takes the owner's lock.
	refresh func() ([]inventory.Offer, int32, int32)

	stillValid func(w *world.World, rng, x, y, z float64) bool
}

func (c *client) openMerchant(m *merchant) error {
	if err := c.closeCurrentWindow(false); err != nil {
		return err
	}
	window := &openWindow{kind: windowMerchant, w: c.theWorld(), trader: m}
	window.Offers = m.offers
	c.player.Inventory(func(*player.Inventory) {
		window.id = c.container.click.OpenWindow()
	})
	c.setOpenWindow(window)

	view := windowView{kind: window.kind, id: window.id, w: window, srv: c.srv}
	if err := c.openScreen(view); err != nil {
		return err
	}
	var err error
	c.player.Inventory(func(inv *player.Inventory) {
		if err = c.sendContainerContent(view, inv); err != nil {
			return
		}
		if len(m.offers) == 0 {
			return
		}
		err = c.writePacket(protocol.IDPlayMerchantOffers, "merchant offers", merchantOffersPayload(window.id, m))
	})
	return err
}

func merchantOffersPayload(windowID int32, m *merchant) []byte {
	var b protocol.Buffer
	b.PutVarInt(windowID)
	b.PutVarInt(int32(len(m.offers)))
	for _, o := range m.offers {
		putItemCost(&b, o.CostA)
		b.PutSlot(o.Result)
		b.PutBool(o.HasCostB())
		if o.HasCostB() {
			putItemCost(&b, o.CostB)
		}
		b.PutBool(o.OutOfStock())
		b.PutI32(o.Uses)
		b.PutI32(o.MaxUses)
		b.PutI32(o.XP)
		b.PutI32(o.SpecialPrice)
		b.PutF32(o.PriceMultiplier)
		b.PutI32(o.Demand)
	}
	b.PutVarInt(m.level)
	b.PutVarInt(m.xp)
	b.PutBool(m.regular)
	b.PutBool(m.canRestock)
	return b.Bytes()
}

func putItemCost(b *protocol.Buffer, cost inventory.Cost) {
	b.PutVarInt(cost.ItemID)
	b.PutVarInt(cost.Count)
	cost.PutPredicate(b)
}

func (c *client) handleSelectTrade(r *protocol.Reader) error {
	index := r.ReadVarInt()
	if err := r.Err(); err != nil {
		return c.decodeFailure("select_trade", err)
	}
	view := c.currentView()
	if view.kind != windowMerchant || view.w == nil {
		return nil
	}
	var outcome inventory.Outcome
	var resultValid bool
	slots := map[int32]protocol.ItemStack{}
	c.player.Inventory(func(inv *player.Inventory) {
		view.w.Hint = index
		click := view.clickView(inv)
		if inventory.RecomputeMerchant(click.Menu, click.Offers, click.Hint) {
			outcome.Announce = append(outcome.Announce, inventory.MerchantResultSlot)
		}
		inventory.SelectTrade(click, inv, index, &outcome)
		view.w.SlotsChanged(view.kind, inv, &outcome, false)
		resultValid = !view.w.Menu[inventory.MerchantResultSlot].Empty()
		for _, slot := range outcome.Announce {
			if slot >= 0 && slot < view.slots() {
				slots[slot] = view.stack(inv, slot)
			}
		}
	})
	ordered := slices.Sorted(maps.Keys(slots))
	var sendErr error
	c.player.Inventory(func(inv *player.Inventory) {
		for _, slot := range ordered {
			if sendErr = c.sendContainerSlot(inv, view, slot, slots[slot]); sendErr != nil {
				return
			}
		}
	})
	if sendErr != nil {
		return sendErr
	}
	if outcome.MerchantUpdated && view.w.trader.tradeUpdated != nil {
		view.w.trader.tradeUpdated(resultValid)
	}
	if outcome.Visible {
		c.broadcastEquipment()
	}
	return nil
}

func (s *Server) resendMerchantOffers(ent *mobEntity) {
	s.mobsMu.Lock()
	resend := ent.resendOffers
	s.mobsMu.Unlock()
	if resend != nil {
		resend()
	}
}

func (c *client) resendOffers(mm *merchant) {
	c.replaceOffers(mm, false, func(fresh []inventory.Offer) {
		for i := range fresh {
			if i < len(mm.offers) {
				fresh[i].SpecialPrice = mm.offers[i].SpecialPrice
			}
		}
	})
}

func (c *client) repriceOffers(mm *merchant, reputation int) {
	hero, heroed := c.player.Effect(heroOfTheVillage)
	c.replaceOffers(mm, true, func(fresh []inventory.Offer) {
		priceOffers(fresh, reputation, hero, heroed)
	})
}

func priceOffers(offers []inventory.Offer, reputation int, hero effect.Instance, heroed bool) {
	for i := range offers {
		offers[i].SpecialPrice = 0
	}
	if reputation != 0 {
		inventory.ReputationDiscount(offers, reputation)
	}
	if heroed {
		inventory.HeroDiscount(offers, hero.Amplifier)
	}
}

func (c *client) replaceOffers(mm *merchant, updateSell bool, price func([]inventory.Offer)) {
	fresh, level, xp := mm.refresh()
	if len(fresh) == 0 {
		return
	}
	view := c.currentView()
	if view.kind != windowMerchant || view.w == nil || view.w.trader != mm {
		return
	}
	c.player.Inventory(func(inv *player.Inventory) {
		price(fresh)
		mm.offers, mm.level, mm.xp = fresh, level, xp
		view.w.Offers = fresh
		_ = c.writePacket(protocol.IDPlayMerchantOffers, "merchant offers", merchantOffersPayload(view.id, mm))
		if click := view.clickView(inv); updateSell && inventory.RecomputeMerchant(click.Menu, click.Offers, click.Hint) {
			_ = c.sendContainerSlot(inv, view, inventory.MerchantResultSlot, view.stack(inv, inventory.MerchantResultSlot))
		}
	})
}
