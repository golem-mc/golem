package protocol

import "slices"

func (s ItemStack) ChargedProjectiles() []ItemStack {
	items, _ := s.ChargedProjectilesOf()
	return items
}

func (s ItemStack) ChargedProjectilesOf() ([]ItemStack, bool) {
	for _, raw := range s.Raw {
		if raw.Type == DataComponentChargedProjectiles {
			items, ok := bundleItemsOf(raw.Data)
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
	}
	return nil, false
}

func (s *ItemStack) SetChargedProjectiles(items []ItemStack) {
	s.SetChargedProjectilesPatch(items, false)
}

func (s *ItemStack) SetChargedProjectilesPatch(items []ItemStack, keepEmpty bool) {
	if len(items) == 0 && !keepEmpty {
		s.ResetComponent(DataComponentChargedProjectiles)
		return
	}
	var value Buffer
	value.PutBundleContents(items)
	s.Raw = slices.Clone(s.Raw)
	s.putRaw(RawComponent{Type: DataComponentChargedProjectiles, Data: value.Bytes()})
	s.intangibleLoaded = nil
	if slices.ContainsFunc(items, func(item ItemStack) bool { return item.Intangible }) {
		s.intangibleLoaded = make([]bool, len(items))
		for i, item := range items {
			s.intangibleLoaded[i] = item.Intangible
		}
	}
}
