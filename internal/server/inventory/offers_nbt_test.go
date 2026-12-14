package inventory

import (
	"reflect"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

func TestOffersFromTagReadsNumericCodecValues(t *testing.T) {
	for name, number := range map[string]nbt.Tag{
		"byte": nbt.Byte(2), "short": nbt.Short(2), "int": nbt.Int(2),
		"long": nbt.Long(2), "float": nbt.Float(2.75), "double": nbt.Double(2.75),
		"invalid": nbt.String("2"),
	} {
		t.Run(name, func(t *testing.T) {
			recipe := recipeOf("minecraft:emerald", "minecraft:bread", 0)
			for _, key := range []string{"uses", "maxUses", "xp", "specialPrice", "demand", "priceMultiplier", "rewardExp"} {
				recipe[key] = number
			}
			offer, ok := offerFromTag(recipe)
			if !ok {
				t.Fatal("numeric recipe was rejected")
			}
			want := Offer{CostA: offer.CostA, Result: offer.Result, Uses: 2, MaxUses: 2, XP: 2, SpecialPrice: 2, Demand: 2, PriceMultiplier: 2, RewardExp: true}
			if name == "float" || name == "double" {
				want.PriceMultiplier = 2.75
			} else if name == "invalid" {
				want = Offer{CostA: offer.CostA, Result: offer.Result, MaxUses: 4, XP: 1, RewardExp: true}
			}
			if !reflect.DeepEqual(offer, want) {
				t.Errorf("offer = %+v, want %+v", offer, want)
			}
		})
	}
	for _, reward := range []nbt.Tag{nbt.Short(0), nbt.Int(0), nbt.Long(0), nbt.Float(0), nbt.Double(0), nbt.Double(0.5)} {
		recipe := recipeOf("minecraft:emerald", "minecraft:bread", 0)
		recipe["rewardExp"] = reward
		offer, ok := offerFromTag(recipe)
		if !ok || offer.RewardExp != (reward == nbt.Double(0.5)) {
			t.Errorf("rewardExp %v: offer = %+v, ok = %v", reward, offer, ok)
		}
	}
}

func recipeOf(buy, sell string, uses int32) nbt.Compound {
	return nbt.Compound{
		"buy":     nbt.Compound{"id": nbt.String(buy), "count": nbt.Int(2)},
		"sell":    nbt.Compound{"id": nbt.String(sell), "count": nbt.Int(6)},
		"uses":    nbt.Int(uses),
		"maxUses": nbt.Int(16),
		"xp":      nbt.Int(5),
	}
}

func TestCostFromTagPredicateEncodesDefaultValuesAndDeduplicates(t *testing.T) {
	tests := []struct {
		name       string
		components nbt.Compound
		wantIDs    []int32
		check      func(*testing.T, protocol.ItemStack)
	}{
		{
			name: "default empty list components",
			components: nbt.Compound{
				"minecraft:lore":                nbt.List{},
				"minecraft:attribute_modifiers": nbt.List{},
			},
			wantIDs: []int32{protocol.DataComponentLore, protocol.DataComponentAttributeModifiers},
		},
		{
			name: "default common rarity",
			components: nbt.Compound{
				"minecraft:rarity": nbt.String("common"),
			},
			wantIDs: []int32{protocol.DataComponentRarity},
			check: func(t *testing.T, s protocol.ItemStack) {
				if r, ok := s.RarityOf(); !ok || r != 0 {
					t.Errorf("decoded rarity = %d (ok=%v), want 0", r, ok)
				}
			},
		},
		{
			name: "duplicate qualified and unqualified keys",
			components: nbt.Compound{
				"lore":           nbt.List{},
				"minecraft:lore": nbt.List{},
			},
			wantIDs: []int32{protocol.DataComponentLore},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cost, ok := costFromTag(nbt.Compound{
				"id":         nbt.String("minecraft:emerald"),
				"count":      nbt.Int(1),
				"components": tc.components,
			})
			if !ok {
				t.Fatal("costFromTag rejected valid components")
			}
			var buf protocol.Buffer
			cost.PutPredicate(&buf)
			r := protocol.NewReader(buf.Bytes())
			got, ids, ok := r.ReadExactPredicate()
			if !ok || r.Remaining() != 0 {
				t.Fatalf("ReadExactPredicate ok=%v remaining=%d err=%v", ok, r.Remaining(), r.Err())
			}
			slices.Sort(ids)
			slices.Sort(tc.wantIDs)
			if !slices.Equal(ids, tc.wantIDs) {
				t.Errorf("predicate ids = %v, want %v", ids, tc.wantIDs)
			}
			if tc.check != nil {
				tc.check(t, got)
			}
		})
	}
}
