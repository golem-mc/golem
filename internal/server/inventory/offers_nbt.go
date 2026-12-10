package inventory

import (
	"maps"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/merchant"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func OffersFromTag(tag nbt.Compound) (offers []Offer, saved []int) {
	recipes, _ := nbt.Get[nbt.List](tag, "Recipes")
	for i, item := range recipes.Items {
		recipe, ok := nbt.CompoundView(item)
		if !ok {
			continue
		}
		offer, ok := offerFromTag(recipe)
		if !ok {
			continue
		}
		offers = append(offers, offer)
		saved = append(saved, i)
	}
	return offers, saved
}

func offerFromTag(recipe nbt.Compound) (Offer, bool) {
	buy, ok := nbt.Get[nbt.Compound](recipe, "buy")
	if !ok {
		return Offer{}, false
	}
	costA, ok := costFromTag(buy)
	if !ok {
		return Offer{}, false
	}
	sell, ok := nbt.Get[nbt.Compound](recipe, "sell")
	if !ok {
		return Offer{}, false
	}
	result, ok := registry.StoredStack(sell)
	if !ok {
		return Offer{}, false
	}
	offer := offerFieldsFromTag(recipe)
	offer.CostA, offer.Result = costA, result
	if buyB, ok := nbt.Get[nbt.Compound](recipe, "buyB"); ok {
		if offer.CostB, ok = costFromTag(buyB); !ok {
			return Offer{}, false
		}
	}
	return offer, true
}

func offerFieldsFromTag(recipe nbt.Compound) Offer {
	state := merchant.ReadState(recipe)
	return Offer{
		Uses: state.Uses, MaxUses: state.MaxUses, XP: state.XP,
		SpecialPrice: state.SpecialPrice, Demand: state.Demand,
		PriceMultiplier: state.PriceMultiplier, RewardExp: state.RewardExp,
	}
}

func costFromTag(tag nbt.Compound) (Cost, bool) {
	name, _ := nbt.Get[nbt.String](tag, "id")
	id, ok := registry.ItemID(registry.Qualify(string(name)))
	if !ok {
		return Cost{}, false
	}
	cost := Cost{ItemID: id, Count: intOf(tag, "count", 1)}
	if components, ok := nbt.Get[nbt.Compound](tag, "components"); ok && len(components) > 0 {
		// ItemID -1 keeps ReadComponent from eliding item prototype defaults.
		stack := protocol.ItemStack{ItemID: -1, Count: 1}
		comps := make(nbt.Compound, len(components))
		ids := make([]int32, 0, len(components))
		for k, v := range components {
			if strings.HasPrefix(k, "!") {
				return Cost{}, false
			}
			qk := registry.Qualify(k)
			compID, ok := registry.ComponentID(qk)
			if !ok || !registry.ReadComponent(&stack, qk, v) {
				return Cost{}, false
			}
			if _, exists := comps[qk]; !exists {
				ids = append(ids, compID)
			}
			comps[qk] = nbt.Copy(v)
		}
		cost.Components = comps
		cost.predicate = &stack
		cost.predicateIDs = ids
	}
	return cost, true
}

func intOf(tag nbt.Compound, key string, def int32) int32 {
	if v, ok := nbt.IntValue(tag[key]); ok {
		return v
	}
	return def
}

func UpdateOfferState(tag nbt.Compound, update func(uses, maxUses, demand int32) (int32, int32)) nbt.Compound {
	if _, ok := nbt.Get[nbt.List](tag, "Recipes"); !ok {
		return tag
	}
	out, items := copyOfferRecipes(tag)
	for i, item := range items {
		if recipe, ok := item.(nbt.CompoundTag); ok {
			offer := offerFieldsFromTag(recipe.Entries())
			offer.Uses, offer.Demand = update(offer.Uses, offer.MaxUses, offer.Demand)
			items[i] = updatedOfferRecipe(recipe, offer)
		}
	}
	return out
}

func WriteOfferState(tag nbt.Compound, offers []Offer, saved []int) nbt.Compound {
	out, items := copyOfferRecipes(tag)
	for n, i := range saved {
		if i < 0 || i >= len(items) || n >= len(offers) {
			continue
		}
		if recipe, ok := items[i].(nbt.CompoundTag); ok {
			items[i] = updatedOfferRecipe(recipe, offers[n])
		}
	}
	return out
}

func copyOfferRecipes(tag nbt.Compound) (nbt.Compound, []nbt.Tag) {
	recipes, _ := nbt.Get[nbt.List](tag, "Recipes")
	items := append([]nbt.Tag(nil), recipes.Items...)
	out := make(nbt.Compound, len(tag))
	maps.Copy(out, tag)
	out["Recipes"] = nbt.List{Elem: recipes.Elem, Items: items}
	return out, items
}

func updatedOfferRecipe(recipe nbt.CompoundTag, offer Offer) nbt.CompoundTag {
	entry := recipe.Entries()
	var updated nbt.CompoundTag
	if plain, ok := recipe.(nbt.Compound); ok {
		copy := make(nbt.Compound, len(plain)+3)
		maps.Copy(copy, plain)
		updated = copy
	} else {
		updated = nbt.NewOrderedCompound(len(entry))
	}
	for _, key := range [...]string{"buy", "buyB"} {
		if cost, ok := entry[key]; ok {
			updated.Set(key, registry.ItemCostTag(cost))
		}
	}
	if sell, ok := entry["sell"]; ok {
		updated.Set("sell", sell)
	}
	writeOfferFields(updated, offer)
	return updated
}

func writeOfferFields(recipe nbt.CompoundTag, offer Offer) {
	state := merchant.State{
		Uses: offer.Uses, MaxUses: offer.MaxUses, XP: offer.XP,
		SpecialPrice: offer.SpecialPrice, Demand: offer.Demand,
		PriceMultiplier: offer.PriceMultiplier, RewardExp: offer.RewardExp,
	}
	state.WriteTo(recipe)
}
