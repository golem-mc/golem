package protocol

import "slices"

func (s *ItemStack) NotePatch(types ...int32) {
	for _, t := range types {
		if slices.Contains(s.patchOrder, t) {
			continue
		}
		s.patchOrder = slices.Concat(s.patchOrder, []int32{t})
	}
}

func (s *ItemStack) ForgetPatch(types ...int32) {
	if len(s.patchOrder) == 0 {
		return
	}
	has := false
	for _, t := range s.patchOrder {
		if slices.Contains(types, t) {
			has = true
			break
		}
	}
	if !has {
		return
	}
	kept := make([]int32, 0, len(s.patchOrder)-1)
	for _, t := range s.patchOrder {
		if !slices.Contains(types, t) {
			kept = append(kept, t)
		}
	}
	s.patchOrder = kept
}

func (s ItemStack) PatchOrdered(ids []int32) []int32 {
	if len(s.patchOrder) == 0 || len(ids) < 2 {
		return ids
	}
	out := slices.Clone(ids)
	s.orderPatch(out)
	return out
}

func (s ItemStack) orderPatch(ids []int32) {
	if len(s.patchOrder) == 0 || len(ids) < 2 {
		return
	}
	var buf [32]int32
	ranks := buf[:0]
	for _, id := range ids {
		r := slices.Index(s.patchOrder, id)
		if r < 0 {
			r = len(s.patchOrder)
		}
		ranks = append(ranks, int32(r))
	}
	for i := 1; i < len(ids); i++ {
		for j := i; j > 0 && ranks[j-1] > ranks[j]; j-- {
			ranks[j-1], ranks[j] = ranks[j], ranks[j-1]
			ids[j-1], ids[j] = ids[j], ids[j-1]
		}
	}
}

const (
	DataComponentDebugStickState = 59
	DataComponentRecipes         = 68
)
