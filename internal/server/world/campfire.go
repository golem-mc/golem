package world

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

const CampfireSlots = 4

const campfireCoolSpeed = 2

func (b *BlockEntity) PlaceFood(stack protocol.ItemStack) bool {
	recipe := registry.CookingMatch(KindCampfire.Name(), stack)
	if recipe == nil {
		return false
	}
	for slot := range b.Slots {
		if !b.Slots[slot].Empty() {
			continue
		}
		one := stack
		one.Count = 1
		b.Put(slot, one)
		b.CampfireTotals[slot] = recipe.CookTime
		b.CampfireProgress[slot] = 0
		return true
	}
	return false
}

func (b *BlockEntity) CampfireTick(lit bool) (results []protocol.ItemStack, changed bool) {
	return b.CampfireTickWith(lit, nil)
}

// cook may release the entity's lock, so a changed slot is left alone.
func (b *BlockEntity) CampfireTickWith(lit bool, cook func(slot int, source, result protocol.ItemStack) (protocol.ItemStack, bool)) (results []protocol.ItemStack, changed bool) {
	if b.cookReset.Load() && b.cookReset.Swap(false) {
		b.CookCheck = ""
	}
	for slot := range b.Slots {
		if !lit {
			if b.CampfireProgress[slot] > 0 {
				changed = true
				b.CampfireProgress[slot] = min(max(b.CampfireProgress[slot]-campfireCoolSpeed, 0), b.CampfireTotals[slot])
			}
			continue
		}
		if b.Slots[slot].Empty() {
			continue
		}
		changed = true
		b.CampfireProgress[slot]++
		if b.CampfireProgress[slot] < b.CampfireTotals[slot] {
			continue
		}
		result := b.Slots[slot]
		if recipe := registry.CookingMatchCached(KindCampfire.Name(), result, &b.CookCheck); recipe != nil {
			result = registry.CookingResult(recipe)
		}
		if cook != nil {
			source := b.Slots[slot]
			var ok bool
			if result, ok = cook(slot, source, result); !ok || b.Slots[slot].ItemID != source.ItemID || b.removed.Load() {
				continue
			}
		}
		if !result.Empty() {
			results = append(results, result)
		}
		b.Put(slot, protocol.ItemStack{})
	}
	return results, changed
}

func (p *Physics) campfireShapeUpdate(x, y, z int32, d [3]int32, state uint16, changes *[]BlockChange) {
	if blocklogic.Opposite(directionOf(d)) != dirDown {
		return
	}
	want := registry.BlockOf(p.w.BlockAt(x, y-1, z)) == registry.BlockHayBlock
	if want == registry.StateBool(state, registry.PropSignalFire) {
		return
	}
	next, _ := registry.WithBool(state, registry.PropSignalFire, want)
	p.setClientShaped(x, y, z, next, changes)
}
