package rules

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

type EnchOffer struct {
	Enchantment int32
	Level       int32
}

func itemEnchantable(stack protocol.ItemStack) int {
	return int(registry.StackEnchantable(stack))
}

func isPlainBook(stack protocol.ItemStack) bool {
	return registry.Item(stack.ItemID) == registry.ItemBook
}

func EnchantmentOfferCost(r *JavaRandom, slot, bookcases, enchantable int) int {
	if enchantable == 0 {
		return 0
	}
	if bookcases > 15 {
		bookcases = 15
	}
	selected := int(r.NextIntBound(8)) + 1 + (bookcases >> 1) + int(r.NextIntBound(int32(bookcases)+1))
	switch slot {
	case 0:

		return max(selected/3, 1)
	case 1:
		return selected*2/3 + 1
	default:
		return max(selected, bookcases*2)
	}
}

func enchantmentPrimary(def *registry.EnchantmentDef, itemID int32, isBook bool) bool {
	if isBook {
		return true
	}
	return def.Supports(registry.Item(itemID)) && def.PrimaryFor(registry.Item(itemID))
}

func enchantmentCompatible(a, b EnchOffer) bool {
	if a.Enchantment == b.Enchantment {
		return false
	}
	if def, ok := registry.EnchantmentEffectsByID(a.Enchantment); ok && def.ExcludesWith(b.Enchantment) {
		return false
	}
	if def, ok := registry.EnchantmentEffectsByID(b.Enchantment); ok && def.ExcludesWith(a.Enchantment) {
		return false
	}
	return true
}

func CanEnchant(stack protocol.ItemStack, id int32) bool {
	def, ok := registry.EnchantmentEffectsByID(id)
	if !ok {
		return false
	}
	if !def.Supports(registry.Item(stack.ItemID)) {
		return false
	}
	existing := stack.Enchantments
	if isEnchantedBook(stack) {
		existing = stack.StoredEnchantments
	}
	for other := range existing {
		if !enchantmentCompatible(EnchOffer{Enchantment: id}, EnchOffer{Enchantment: other}) {
			return false
		}
	}
	return true
}

type enchAvailable struct {
	offer  EnchOffer
	weight int
}

func enchantmentsAvailable(cost int, stack protocol.ItemStack, candidates []int32) []enchAvailable {
	itemID := stack.ItemID
	isBook := isPlainBook(stack)
	var offers []enchAvailable
	for _, id := range candidates {
		def, ok := registry.EnchantmentEffectsByID(id)
		if !ok {
			continue
		}
		if !enchantmentPrimary(def, itemID, isBook) {
			continue
		}
		for level := def.MaxLevel; level >= 1; level-- {
			if cost < int(def.MinCost(level)) || cost > int(def.MaxCost(level)) {
				continue
			}
			offers = append(offers, enchAvailable{offer: EnchOffer{Enchantment: id, Level: level}, weight: int(def.Weight)})
			break
		}
	}
	return offers
}

type EnchantRandom interface {
	NextIntBound(bound int32) int32
	NextFloat() float32
}

func weightedPick(r EnchantRandom, offers []enchAvailable) (EnchOffer, bool) {
	total := 0
	for _, o := range offers {
		total += o.weight
	}
	if total <= 0 {
		return EnchOffer{}, false
	}
	selection := int(r.NextIntBound(int32(total)))
	for _, o := range offers {
		selection -= o.weight
		if selection < 0 {
			return o.offer, true
		}
	}
	return EnchOffer{}, false
}

func SelectEnchantment(r EnchantRandom, stack protocol.ItemStack, cost int, candidates []int32) []EnchOffer {
	enchantable := itemEnchantable(stack)
	if enchantable == 0 {
		return nil
	}

	cost += 1 + int(r.NextIntBound(int32(enchantable/4+1))) + int(r.NextIntBound(int32(enchantable/4+1)))
	span := (r.NextFloat() + r.NextFloat() - 1.0) * 0.15
	bent := float32(cost) + float32(cost)*span
	cost = max(int(math.Floor(float64(bent)+0.5)), 1)

	offers := enchantmentsAvailable(cost, stack, candidates)
	if len(offers) == 0 {
		return nil
	}
	var results []EnchOffer
	if pick, ok := weightedPick(r, offers); ok {
		results = append(results, pick)
	}
	for int(r.NextIntBound(50)) <= cost {
		if len(results) > 0 {
			last := results[len(results)-1]
			kept := offers[:0]
			for _, o := range offers {
				if enchantmentCompatible(last, o.offer) {
					kept = append(kept, o)
				}
			}
			offers = kept
		}
		if len(offers) == 0 {
			break
		}
		if pick, ok := weightedPick(r, offers); ok {
			results = append(results, pick)
		}
		cost /= 2
	}
	return results
}

func EnchantList(r *JavaRandom, seed int32, slot int, stack protocol.ItemStack, cost int) []EnchOffer {
	r.SetSeed(int64(seed) + int64(slot))
	list := SelectEnchantment(r, stack, cost, registry.EnchantingTableIDs())
	if isPlainBook(stack) && len(list) > 1 {
		drop := int(r.NextIntBound(int32(len(list))))
		list = append(list[:drop], list[drop+1:]...)
	}
	return list
}

func EnchantOffers(seed int32, bookcases int, stack protocol.ItemStack) (costs, clues, levels [3]int32) {
	if stack.Empty() || !stackEnchantable(stack) {
		return [3]int32{}, [3]int32{-1, -1, -1}, [3]int32{-1, -1, -1}
	}
	r := NewJavaRandom(int64(seed))
	for i := range costs {
		c := EnchantmentOfferCost(r, i, bookcases, itemEnchantable(stack))
		clues[i] = -1
		levels[i] = -1
		if c < i+1 {
			continue
		}
		costs[i] = int32(c)
	}
	for i := range costs {
		if costs[i] <= 0 {
			continue
		}
		list := EnchantList(r, seed, i, stack, int(costs[i]))
		if len(list) == 0 {
			continue
		}
		pick := int(r.NextIntBound(int32(len(list))))
		clues[i] = list[pick].Enchantment
		levels[i] = list[pick].Level
	}
	return costs, clues, levels
}

func stackEnchantable(stack protocol.ItemStack) bool {
	return itemEnchantable(stack) != 0 && !stack.Removes(protocol.DataComponentEnchantments) && len(stack.Enchantments) == 0
}
