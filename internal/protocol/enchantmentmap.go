package protocol

import (
	"maps"
	"slices"
)

func (s ItemStack) EnchantmentIDs(stored bool) []int32 {
	levels, order := s.Enchantments, s.enchantmentOrder
	if stored {
		levels, order = s.StoredEnchantments, s.storedEnchantmentOrder
	}
	ids := make([]int32, 0, len(levels))
	seen := make(map[int32]bool, len(levels))
	for _, id := range order {
		if _, present := levels[id]; present && !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	if len(ids) != len(levels) {
		for _, id := range slices.Sorted(maps.Keys(levels)) {
			if !seen[id] {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func (s *ItemStack) SetEnchantments(stored bool, levels map[int32]int32, order ...int32) {
	if len(order) == 0 {
		order = s.EnchantmentIDs(stored)
	}
	component := int32(DataComponentEnchantments)
	if stored {
		component = DataComponentStoredEnchantments
	}
	s.clearRemoval(component)
	if stored {
		s.kept &^= keptStoredEnchantments
	}
	if len(levels) > 0 {
		s.NotePatch(component)
	} else {
		s.ForgetPatch(component)
	}
	if stored {
		s.StoredEnchantments, s.storedEnchantmentOrder = maps.Clone(levels), slices.Clone(order)
		s.storedEnchantmentOrder = s.EnchantmentIDs(true)
	} else {
		s.Enchantments, s.enchantmentOrder = maps.Clone(levels), slices.Clone(order)
		s.enchantmentOrder = s.EnchantmentIDs(false)
	}
}

func (s *ItemStack) SetEnchantment(stored bool, id, level int32) {
	levels := s.Enchantments
	if stored {
		levels = s.StoredEnchantments
	}
	next := make(map[int32]int32, len(levels)+1)
	maps.Copy(next, levels)
	if level <= 0 {
		delete(next, id)
	} else {
		next[id] = min(level, 255)
	}
	s.SetEnchantments(stored, next)
}
