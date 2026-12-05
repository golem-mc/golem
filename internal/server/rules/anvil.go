package rules

import (
	"maps"
	"strings"
	"unicode"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

type AnvilAnswer struct {
	Result protocol.ItemStack

	Cost int32

	Consumed int32

	OnlyRenaming bool
}

func isEnchantedBook(stack protocol.ItemStack) bool {
	return registry.Item(stack.ItemID) == registry.ItemEnchantedBook
}

func anvilUsingBook(extra protocol.ItemStack) bool {
	if isEnchantedBook(extra) {
		return !extra.Removes(protocol.DataComponentStoredEnchantments)
	}
	return extra.StoredEnchantments != nil
}

func anvilEnchantmentsOf(stack protocol.ItemStack) map[int32]int32 {
	return *enchantmentComponent(&stack)
}

func enchantmentComponent(stack *protocol.ItemStack) *map[int32]int32 {
	if isEnchantedBook(*stack) {
		return &stack.StoredEnchantments
	}
	return &stack.Enchantments
}

func canStoreEnchantments(stack protocol.ItemStack) bool {
	if isEnchantedBook(stack) {
		return !stack.Removes(protocol.DataComponentStoredEnchantments)
	}
	return !stack.Removes(protocol.DataComponentEnchantments)
}

func anvilCanEnchant(def *registry.EnchantmentDef, itemID int32) bool {
	return def.Supports(registry.Item(itemID))
}

func anvilCompatible(a, b int32) bool {
	return enchantmentCompatible(EnchOffer{Enchantment: a}, EnchOffer{Enchantment: b})
}

func IncreasedRepairCost(cost int32) int32 {
	return clampInt32(int64(cost)*2 + 1)
}

func FilterText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, c := range s {
		if c != 0xA7 && c >= 32 && c != 127 {
			b.WriteRune(c)
		}
	}
	return b.String()
}

const AnvilNameLimit = 50

func AnvilValidateName(name string) (string, bool) {
	filtered := FilterText(name)
	if javaStringLength(filtered) > AnvilNameLimit {
		return "", false
	}
	return filtered, true
}

func javaStringLength(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r > 0xFFFF {
			n++
		}
	}
	return n
}

func AnvilCombine(base, extra protocol.ItemStack, name string, creative bool) AnvilAnswer {
	if base.Empty() || !canStoreEnchantments(base) {
		return AnvilAnswer{}
	}

	var work int32
	sum := int64(base.RepairCost) + int64(extra.RepairCost)
	repairItemCountCost := int32(0)
	namingCost := int32(0)
	usingBook := anvilUsingBook(extra)

	copyOf := base
	copyOf.Enchantments = cloneEnchantments(base.Enchantments)
	copyOf.StoredEnchantments = cloneEnchantments(base.StoredEnchantments)

	maxDamage := registry.StackMaxDamage(base)
	if !registry.StackDamageable(base) {
		maxDamage = 0
	}
	merged := cloneEnchantments(anvilEnchantmentsOf(base))

	if !extra.Empty() {

		if maxDamage > 0 && registry.StackRepairs(base, extra.ItemID) {

			damage := registry.ClampDamage(base.Damage, maxDamage)
			k := min(damage, maxDamage/4)
			if k <= 0 {
				return AnvilAnswer{}
			}
			m := int32(0)
			for k > 0 && m < extra.Count {
				damage -= k
				work++
				k = min(damage, maxDamage/4)
				m++
			}
			copyOf.SetDamage(damage)
			repairItemCountCost = m
		} else {
			if !usingBook && (!sameItem(base, extra) || maxDamage <= 0) {

				return AnvilAnswer{}
			}
			if maxDamage > 0 && !usingBook {

				baseDamage := registry.ClampDamage(base.Damage, maxDamage)
				extraMax := registry.StackMaxDamage(extra)
				extraRemaining := extraMax - registry.ClampDamage(extra.Damage, extraMax)
				restored := maxDamage - baseDamage + extraRemaining + maxDamage*12/100
				damage := max(maxDamage-restored, 0)
				if damage < baseDamage {
					copyOf.SetDamage(damage)
					work += 2
				}
			}

			extraEnch := anvilEnchantmentsOf(extra)
			if len(extraEnch) > 0 && merged == nil {
				merged = make(map[int32]int32, len(extraEnch))
			}
			var applied, rejected bool
			for _, id := range sortedEnchantmentIDs(extraEnch) {
				level := extraEnch[id]
				mergedLevel := level
				if own, ok := merged[id]; ok {
					if own == level {
						mergedLevel = level + 1
					} else {
						mergedLevel = max(own, level)
					}
				}
				def, known := registry.EnchantmentEffectsByID(id)
				canEnchant := known
				if canEnchant && !creative && !isEnchantedBook(base) && !anvilCanEnchant(def, base.ItemID) {
					canEnchant = false
				}

				for other := range merged {
					if other != id && !anvilCompatible(id, other) {
						canEnchant = false
						work++
					}
				}
				if !canEnchant {
					rejected = true
					continue
				}
				applied = true
				if known && mergedLevel > def.MaxLevel {
					mergedLevel = def.MaxLevel
				}
				merged[id] = mergedLevel
				j1 := int32(1)
				if known {
					j1 = def.AnvilCost
					if usingBook {
						j1 = max(j1/2, 1)
					}
				}
				work += j1 * mergedLevel
				if base.Count > 1 {

					work = 40
				}
			}
			if rejected && !applied {
				return AnvilAnswer{}
			}
		}
	}

	if name == "" || strings.IndexFunc(name, func(r rune) bool { return !isStringWhitespace(r) }) < 0 {
		if base.CustomName != nil {
			namingCost = 1
			work++
			copyOf.CustomName = nil
		}
	} else if ItemName(base).Plain() != name {
		namingCost = 1
		work++
		text := protocol.Text{Text: name}
		copyOf.CustomName = &text
	}
	cost := int32(0)
	if work > 0 {
		cost = clampInt32(sum + int64(work))
	}

	onlyRenaming := namingCost == work && namingCost > 0
	if onlyRenaming && cost >= 40 {
		cost = 39
	}

	if work <= 0 || (cost >= 40 && !creative) {
		return AnvilAnswer{Cost: cost}
	}

	repairCost := max(base.RepairCost, extra.RepairCost)
	if !onlyRenaming {
		repairCost = IncreasedRepairCost(repairCost)
	}
	copyOf.SetRepairCost(repairCost)

	if isEnchantedBook(base) {
		copyOf.SetEnchantments(true, merged)
	} else {
		copyOf.SetEnchantments(false, merged)
	}
	return AnvilAnswer{Result: copyOf, Cost: cost, Consumed: repairItemCountCost, OnlyRenaming: onlyRenaming}
}

func AnvilTake(extra protocol.ItemStack, answer AnvilAnswer) protocol.ItemStack {
	if answer.Consumed > 0 {
		if !extra.Empty() && extra.Count > answer.Consumed {
			left := extra
			left.Count = extra.Count - answer.Consumed
			return left
		}
		return protocol.ItemStack{}
	}
	if answer.OnlyRenaming {
		return extra
	}
	return protocol.ItemStack{}
}

func sameItem(a, b protocol.ItemStack) bool {
	return !a.Empty() && a.ItemID == b.ItemID
}

func cloneEnchantments(m map[int32]int32) map[int32]int32 {
	if m == nil {
		return nil
	}
	c := make(map[int32]int32, len(m))
	maps.Copy(c, m)
	return c
}

func sortedEnchantmentIDs(m map[int32]int32) []int32 {
	if len(m) == 0 {
		return nil
	}
	ids := make([]int32, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	for i := 1; i < len(ids); i++ {
		for j := i; j > 0 && ids[j] < ids[j-1]; j-- {
			ids[j], ids[j-1] = ids[j-1], ids[j]
		}
	}
	return ids
}

func isStringWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\x0B', '\f', '\r', 0x1C, 0x1D, 0x1E, 0x1F:
		return true
	}
	return unicode.In(r, unicode.Zs, unicode.Zl, unicode.Zp)
}

func clampInt32(v int64) int32 {
	if v > 0x7FFFFFFF {
		return 0x7FFFFFFF
	}
	if v < 0 {
		return 0
	}
	return int32(v)
}

const anvilDamageChance = 0.12

func AnvilWears(roll float64) bool { return roll < anvilDamageChance }
