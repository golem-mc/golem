package rules

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func FillLoot(name string, ctx *LootContext, rng LootRand, slots []protocol.ItemStack) bool {
	return FillLootReviewed(name, ctx, rng, slots, nil)
}

func FillLootReviewed(name string, ctx *LootContext, rng LootRand, slots []protocol.ItemStack, review func([]protocol.ItemStack) []protocol.ItemStack) bool {
	table, ok := registry.FindLootTable(name)
	if !ok {
		return false
	}
	rng = ctx.RandomFor(table.RandomSequence, rng)
	stacks := rollLootTable(nil, name, table, ctx, rng)
	if review != nil {
		stacks = review(stacks)
	}
	var free []int
	for i := range slots {
		if slots[i].Empty() {
			free = append(free, i)
		}
	}
	shuffle(rng, len(free), func(i, j int) { free[i], free[j] = free[j], free[i] })
	stacks = shuffleAndSplit(stacks, len(free), rng)
	for _, stack := range stacks {
		if len(free) == 0 {
			break
		}
		slots[free[len(free)-1]] = stack
		free = free[:len(free)-1]
	}
	return true
}

func shuffleAndSplit(stacks []protocol.ItemStack, free int, rng LootRand) []protocol.ItemStack {
	var result, splittable []protocol.ItemStack
	for _, s := range stacks {
		switch {
		case s.Empty():
		case s.Count <= 1:
			result = append(result, s)
		default:
			splittable = append(splittable, s)
		}
	}
	for free-len(result)-len(splittable) > 0 && len(splittable) > 0 {
		i := nextIntBetween(rng, 0, len(splittable)-1)
		stack := splittable[i]
		splittable = append(splittable[:i], splittable[i+1:]...)
		take := int32(nextIntBetween(rng, 1, int(stack.Count)/2))
		part := stack
		part.Count = take
		stack.Count -= take
		if stack.Count > 1 && nextBoolean(rng) {
			splittable = append(splittable, stack)
		} else {
			result = append(result, stack)
		}
		if part.Count > 1 && nextBoolean(rng) {
			splittable = append(splittable, part)
		} else {
			result = append(result, part)
		}
	}
	result = append(result, splittable...)
	shuffle(rng, len(result), func(i, j int) { result[i], result[j] = result[j], result[i] })
	return result
}

func nextIntBetween(rng LootRand, lo, hi int) int {
	if lo >= hi {
		return lo
	}
	return lo + rng.Intn(hi-lo+1)
}

func shuffle(rng LootRand, n int, swap func(i, j int)) {
	for i := n; i > 1; i-- {
		swap(i-1, rng.Intn(i))
	}
}
