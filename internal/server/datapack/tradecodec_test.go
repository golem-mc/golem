package datapack

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func TestDecodeTradeResultTemplate(t *testing.T) {
	for _, tc := range []struct {
		name, gives string
		count       int32
		removed     bool
	}{
		{"string", `"diamond"`, 1, false},
		{"default count", `{"id":"minecraft:diamond"}`, 1, false},
		{"maximum count", `{"id":"diamond","count":99}`, 99, false},
		{"fraction", `{"id":"diamond","count":2.9}`, 2, false},
		{"removal", `{"id":"diamond","components":{"!minecraft:tool":{}}}`, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trade, err := DecodeVillagerTrade(fmt.Appendf(nil, `{"wants":{"id":"emerald"},"gives":%s}`, tc.gives))
			if err != nil {
				t.Fatal(err)
			}
			stack := trade.GivesStack
			if stack == nil || stack.ItemID != int32(registry.ItemDiamond) || stack.Count != tc.count || stack.Removes(protocol.DataComponentTool) != tc.removed {
				t.Fatalf("trade = %+v, stack = %+v", trade, stack)
			}
		})
	}
}

func TestDecodeVillagerTradeProvidersPredicatesAndComponents(t *testing.T) {
	trade, err := DecodeVillagerTrade([]byte(`{
		"wants":{"id":"minecraft:emerald","count":{"type":"minecraft:uniform","min":2,"max":5},"components":{"minecraft:custom_name":"Token"}},
		"additional_wants":{"id":"minecraft:book","count":{"type":"minecraft:uniform","min":1,"max":2}},
		"gives":{"id":"minecraft:diamond_sword","count":1},
		"max_uses":{"type":"minecraft:uniform","min":3,"max":6},
		"xp":{"type":"minecraft:uniform","min":2,"max":4},
		"reputation_discount":{"type":"minecraft:uniform","min":0.05,"max":0.2},
		"merchant_predicate":{"type":"minecraft:entity_properties","entity":"this","predicate":{"nbt":"{Tags:[\"vip\"]}"}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if trade.Wants.CountProvider == nil || trade.Extra.CountProvider == nil ||
		trade.MaxUsesProvider == nil || trade.XPProvider == nil || trade.DiscountProvider == nil ||
		trade.MerchantPredicate == nil || len(trade.Wants.Components) != 1 {
		t.Fatalf("decoded trade missing dynamic fields: %+v", trade)
	}
	if _, err := DecodeVillagerTrade([]byte(`{"wants":{"id":"emerald","components":{"!minecraft:damage":{}}},"gives":"stick"}`)); err == nil {
		t.Fatal("expected exact component predicate removal to fail")
	}
	set, err := DecodeTradeSet([]byte(`{"amount":{"type":"minecraft:uniform","min":1,"max":3},"trades":["pk:a"]}`))
	if err != nil || set.AmountProvider == nil {
		t.Fatalf("DecodeTradeSet = %+v, err = %v", set, err)
	}
}
