package datapack

import (
	"slices"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

var tradeKeys = []string{
	"wants", "additional_wants", "gives", "max_uses", "reputation_discount", "xp",
	"merchant_predicate", "given_item_modifiers", "given_item_modifier", "double_trade_price_enchantments",
}

func DecodeVillagerTrade(data []byte) (trade registry.VillagerTrade, err error) {
	defer recoverLoot(&err)
	t := object(parseJSON(data), "villager trade")
	for k := range t {
		if !slices.Contains(tradeKeys, k) {
			fail("key %q is not modelled", k)
		}
	}
	d := lootDecoder{ResourceDecoder: liveResourceDecoder(), legacyFunctions: true}
	trade = registry.VillagerTrade{MaxUses: 4, XP: 1}
	cost := func(key string, req bool) registry.TradeCost {
		v, ok := t[key]
		if !ok {
			if req {
				fail("No key %s in MapLike[%s]", key, snbt(t))
			}
			return registry.TradeCost{}
		}
		o := object(v, key)
		name := registry.Qualify(requireStr(o, "id"))
		itemID, ok := registry.ItemID(name)
		if !ok {
			fail("Unknown item %s", name)
		}
		c := registry.TradeCost{Item: name, Count: 1}
		if raw, ok := o["count"]; ok {
			p := d.intProvider(raw)
			if con, ok := p.(registry.LootConstant); ok {
				c.Count = int32(con.Value)
			} else {
				c.CountProvider = p
			}
		}
		if comps, ok := o["components"]; ok {
			c.Components = d.exactComponents(comps, itemID)
		}
		return c
	}
	trade.Wants = cost("wants", true)
	trade.Extra = cost("additional_wants", false)
	trade.GivesStack = new(d.tradeResult(required(t, "gives")))
	intField := func(key string, dst *int32, provider *registry.LootNumber) {
		if v, ok := t[key]; ok {
			p := d.intProvider(v)
			if con, ok := p.(registry.LootConstant); ok {
				*dst = int32(con.Value)
			} else {
				*provider = p
			}
		}
	}
	intField("max_uses", &trade.MaxUses, &trade.MaxUsesProvider)
	intField("xp", &trade.XP, &trade.XPProvider)
	if v, ok := t["reputation_discount"]; ok {
		p := d.floatProvider(v)
		if con, ok := p.(registry.LootConstant); ok {
			trade.Discount = float32(con.Value)
		} else {
			trade.DiscountProvider = p
		}
	}
	if v, ok := t["merchant_predicate"]; ok {
		trade.MerchantPredicate = d.conditionHolder(v)
	}
	if v, ok := t["given_item_modifier"]; ok {
		if _, both := t["given_item_modifiers"]; both {
			fail("both given_item_modifier and given_item_modifiers")
		}
		trade.Modifiers = d.modifierHolders(v)
	} else {
		trade.Modifiers = d.modifierHolders(t["given_item_modifiers"])
	}
	if v, ok := t["double_trade_price_enchantments"]; ok {
		trade.DoublePrice = holderSet(v, "enchantment", registry.EnchantmentTagMembers)
		if tag, ok := v.(string); ok && strings.HasPrefix(tag, "#") {
			trade.DoublePrice, trade.DoublePriceTag = nil, registry.Qualify(tag[1:])
		}
	}
	return trade, nil
}

func (decoder ResourceDecoder) exactComponents(v any, itemID int32) nbt.Compound {
	m := object(v, "components")
	if len(m) == 0 {
		return nil
	}
	out := make(nbt.Compound, len(m))
	for name, value := range m {
		if strings.HasPrefix(name, "!") {
			fail("exact component predicate cannot remove %s", name)
		}
		tag, n, err := nbt.ParseValueTag(snbt(value))
		probe := protocol.ItemStack{ItemID: itemID, Count: 1}
		if err != nil || n == 0 || !decoder.tags.ReadComponent(&probe, name, tag) {
			fail("Failed to decode %s: %s", name, snbt(value))
		}
		out[registry.Qualify(name)] = tag
	}
	return out
}

func (decoder ResourceDecoder) tradeResult(v any) protocol.ItemStack {
	if name, ok := v.(string); ok {
		return protocol.ItemStack{ItemID: recipeItem(name), Count: 1}
	}
	o := object(v, "gives")
	stack := protocol.ItemStack{ItemID: recipeItem(requireStr(o, "id")), Count: 1}
	if _, ok := o["count"]; ok {
		stack.Count = int32(int64(requireNum(o, "count")))
		if stack.Count < 1 || stack.Count > 99 {
			fail("result count %v is not in 1..99", o["count"])
		}
	}
	if components, ok := o["components"]; ok {
		for name, value := range object(components, "components") {
			tag, n, err := nbt.ParseValueTag(snbt(value))
			if err != nil || n == 0 || !decoder.tags.ReadComponent(&stack, name, tag) {
				fail("Failed to decode %s: %s", name, snbt(value))
			}
		}
	}
	return stack
}

func DecodeTradeSet(data []byte) (set registry.PackTradeSet, err error) {
	defer recoverLoot(&err)
	o := object(parseJSON(data), "trade set")
	d := lootDecoder{ResourceDecoder: liveResourceDecoder()}
	amount := d.intProvider(required(o, "amount"))
	if con, ok := amount.(registry.LootConstant); ok {
		set.Amount = int(con.Value)
	} else {
		set.AmountProvider = amount
	}
	if b, ok := o["allow_duplicates"].(bool); ok {
		set.Duplicates = b
	}
	if sequence, ok := o["random_sequence"]; ok {
		set.RandomSequence = qualifiedID(str(sequence, "random_sequence"), "random_sequence")
	}
	switch trades := required(o, "trades").(type) {
	case string:
		set.Trades = []registry.PackTagEntry{tradeHolder(trades)}
	case []any:
		for _, e := range trades {
			set.Trades = append(set.Trades, tradeHolder(str(e, "trade")))
		}
	default:
		fail("trades is not a holder set")
	}
	return set, nil
}

func tradeHolder(s string) registry.PackTagEntry {
	id, tag := strings.CutPrefix(s, "#")
	return registry.PackTagEntry{ID: registry.Qualify(id), Tag: tag, Required: true}
}
