package inventory

import (
	"maps"
	"math"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func DrawOffers(tag nbt.Compound, set registry.TradeSet, villagerType string, rng rules.LootRand, ctx *rules.LootContext) nbt.Compound {
	if ctx == nil {
		ctx = &rules.LootContext{}
	}
	rng = ctx.RandomFor(set.RandomSequence, rng)
	amount := int(evalTradeInt(set.AmountProvider, int32(set.Amount), ctx, rng))
	pool := slices.Clone(set.Trades)
	var drawn []nbt.Tag
	for len(drawn) < amount && len(pool) > 0 {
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
	if t.MerchantPredicate != nil {
		if !rules.TestLootCondition(t.MerchantPredicate, ctx, rng) {
			return false
		}
	} else if len(t.Variants) > 0 && !slices.Contains(t.Variants, villagerType) {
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
	wantsCount := evalTradeInt(t.Wants.CountProvider, t.Wants.Count, ctx, rng) + additional
	wants, ok := costTag(t.Wants, wantsCount)
	if !ok {
		return false
	}
	recipe := nbt.Compound{
		"buy":  wants,
		"sell": registry.StackTag(result),
	}
	if t.Extra.Item != "" {
		extraCount := evalTradeInt(t.Extra.CountProvider, t.Extra.Count, ctx, rng)
		extra, ok := costTag(t.Extra, extraCount)
		if !ok {
			return false
		}
		recipe["buyB"] = extra
	}
	maxUses := max(evalTradeInt(t.MaxUsesProvider, t.MaxUses, ctx, rng), 1)
	xp := max(evalTradeInt(t.XPProvider, t.XP, ctx, rng), 0)
	discount := max(evalTradeFloat(t.DiscountProvider, t.Discount, ctx, rng), 0)
	writeOfferFields(recipe, Offer{
		MaxUses: maxUses, XP: xp,
		PriceMultiplier: discount, RewardExp: true,
	})
	*out = append(*out, recipe)
	return true
}

func evalTradeInt(p registry.LootNumber, constant int32, ctx *rules.LootContext, rng rules.LootRand) int32 {
	if p == nil {
		return constant
	}
	v, err := rules.EvalIntProvider(p, ctx, rng)
	if err != nil {
		return 0
	}
	return v
}

func evalTradeFloat(p registry.LootNumber, constant float32, ctx *rules.LootContext, rng rules.LootRand) float32 {
	if p == nil {
		return constant
	}
	v, err := rules.EvalFloatProvider(p, ctx, rng)
	if err != nil || math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
		return 0
	}
	return v
}

func costTag(c registry.TradeCost, count int32) (nbt.Compound, bool) {
	id, ok := registry.ItemID(c.Item)
	count = min(count, registry.MaxStackSize(id))
	if !ok || count < 1 {
		return nil, false
	}
	tag := nbt.Compound{"id": nbt.String(c.Item), "count": nbt.Int(count)}
	if len(c.Components) > 0 {
		tag["components"] = nbt.Copy(c.Components)
	} else if c.Water {
		tag["components"] = nbt.Compound{"minecraft:potion_contents": nbt.Compound{"potion": nbt.String("minecraft:water")}}
	}
	return tag, true
}
