package protocol

import "slices"

func (s ItemStack) ChargedProjectiles() []ItemStack {
	items, _ := s.ChargedProjectilesOf()
	return items
}

func (s ItemStack) ChargedProjectilesOf() ([]ItemStack, bool) {
	r, ok := s.rawReader(DataComponentChargedProjectiles)
	if !ok {
		return nil, false
	}
	items, ok := readBundleContents(r, 0)
	if !ok {
		return nil, false
	}
	if len(s.intangibleLoaded) == len(items) {
		for i := range items {
			items[i].Intangible = s.intangibleLoaded[i]
		}
	}
	return items, true
}

func (s *ItemStack) SetChargedProjectiles(items []ItemStack) {
	s.SetChargedProjectilesPatch(items, false)
}

func (s *ItemStack) SetChargedProjectilesPatch(items []ItemStack, keepEmpty bool) {
	if len(items) == 0 && !keepEmpty {
		s.ResetComponent(DataComponentChargedProjectiles)
		return
	}
	s.setRaw(DataComponentChargedProjectiles, func(value *Buffer) {
		value.PutBundleContents(items)
	})
	s.intangibleLoaded = nil
	if slices.ContainsFunc(items, func(item ItemStack) bool { return item.Intangible }) {
		s.intangibleLoaded = make([]bool, len(items))
		for i, item := range items {
			s.intangibleLoaded[i] = item.Intangible
		}
	}
}
