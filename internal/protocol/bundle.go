package protocol

import "slices"

func (s ItemStack) BundleContentsOf() ([]ItemStack, bool) {
	for _, raw := range s.Raw {
		if raw.Type == DataComponentBundleContents {
			items, ok := bundleItemsOf(raw.Data)
			if !ok {
				return nil, false
			}
			return items, true
		}
	}
	return nil, false
}

func (s ItemStack) BundleContents() []ItemStack {
	items, _ := s.BundleContentsOf()
	return items
}

func (s *ItemStack) SetBundleContents(items []ItemStack) {
	s.SetBundleContentsPatch(items, false)
}

func (s *ItemStack) SetBundleContentsPatch(items []ItemStack, keepEmpty bool) {
	if len(items) == 0 && !keepEmpty {
		s.ResetComponent(DataComponentBundleContents)
		return
	}
	s.SetExplicitBundleContents(items)
}

func (s *ItemStack) SetExplicitBundleContents(items []ItemStack) {
	var value Buffer
	value.PutBundleContents(items)
	s.Raw = slices.Clone(s.Raw)
	s.putRaw(RawComponent{Type: DataComponentBundleContents, Data: value.Bytes()})
}

func bundleItemsOf(data []byte) ([]ItemStack, bool) {
	return readBundleContents(NewReader(data), 0)
}

func (b *Buffer) PutBundleContents(items []ItemStack) {
	b.PutVarInt(int32(len(items)))
	for _, item := range items {
		b.PutItemTemplate(item)
	}
}

func (b *Buffer) PutItemTemplate(item ItemStack) {
	b.PutVarInt(item.ItemID)
	b.PutVarInt(item.Count)
	components := componentsOf(item)
	item.orderPatch(components)
	b.PutVarInt(int32(len(components)))
	b.PutVarInt(item.Removed.count())
	for _, component := range components {
		b.PutVarInt(component)
		b.PutComponentData(item, component)
	}
	b.putRemovedComponents(item)
}
