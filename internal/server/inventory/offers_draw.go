package inventory

import (
	"maps"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func DrawOffers(tag nbt.Compound, set registry.TradeSet, villagerType string, rng rules.LootRand, ctx *rules.LootContext) nbt.Compound {
	if ctx != nil {
		rng = ctx.RandomFor(set.RandomSequence, rng)
	}
	pool := slices.Clone(set.Trades)
	var drawn []nbt.Tag
	for len(drawn) < set.Amount && len(pool) > 0 {
		i := rng.Intn(len(pool))
		made := offerOf(pool[i], villagerType, rng, &drawn, ctx)
		if !set.Duplicates || !made {
			pool = slices.Delete(pool, i, i+1)
		}
	}
	old, _ := nbt.Get[nbt.List](tag, "Recipes")
	out := make(nbt.Compound, len(tag)+1)
	maps.Copy(out, tag)
	out["Recipes"] = nbt.List{Elem: nbt.TypeCompound, Items: append(slices.Clone(old.Items), drawn...)}
	return out
}

func offerOf(t registry.VillagerTrade, villagerType string, rng rules.LootRand, out *[]nbt.Tag, ctx *rules.LootContext) bool {
	if t.Unsupported || len(t.Variants) > 0 && !slices.Contains(t.Variants, villagerType) {
		return false
	}
	var stack protocol.ItemStack
	if t.GivesStack != nil {
		stack = *t.GivesStack
		stack.Raw = slices.Clone(stack.Raw)
	} else {
		id, ok := registry.ItemID(t.Gives.Item)
		if !ok || t.Gives.Count < 1 {
			return false
		}
		stack = protocol.ItemStack{ItemID: id, Count: t.Gives.Count}
	}
	if !registry.ValidStackTemplate(stack) {
		return false
	}
	result, additional := rules.ApplyTradeModifiers(t.Modifiers, stack, rng, ctx)
	if result.Empty() {
		return false
	}
	for id := range result.StoredEnchantments {
		name, _ := registry.EnchantmentName(id)
		if slices.Contains(t.DoublePrice, name) || t.DoublePriceTag != "" && registry.EnchantmentInTag(id, t.DoublePriceTag) {
			additional *= 2
			break
		}
	}
	cost := t.Wants
	cost.Count += additional
	wants, ok := costTag(cost)
	if !ok {
		return false
	}
	recipe := nbt.Compound{
		"buy":  wants,
		"sell": registry.StackTag(result),
	}
	writeOfferFields(recipe, Offer{
		MaxUses: max(t.MaxUses, 1), XP: max(t.XP, 0),
		PriceMultiplier: max(t.Discount, 0), RewardExp: true,
	})
	if t.Extra.Count > 0 {
		extra, ok := costTag(t.Extra)
		if !ok {
			return false
		}
		recipe["buyB"] = extra
	}
	*out = append(*out, recipe)
	return true
}

func costTag(c registry.TradeCost) (nbt.Compound, bool) {
	id, ok := registry.ItemID(c.Item)
	count := min(c.Count, registry.MaxStackSize(id))
	if !ok || count < 1 {
		return nil, false
	}
	tag := nbt.Compound{"id": nbt.String(c.Item), "count": nbt.Int(count)}
	if c.Water {
		tag["components"] = nbt.Compound{"minecraft:potion_contents": nbt.Compound{"potion": nbt.String("minecraft:water")}}
	}
	return tag, true
}
