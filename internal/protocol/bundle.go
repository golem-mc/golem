package protocol

func (s ItemStack) BundleContentsOf() ([]ItemStack, bool) {
	r, ok := s.rawReader(DataComponentBundleContents)
	if !ok {
		return nil, false
	}
	items, ok := readBundleContents(r, 0)
	if !ok {
		return nil, false
	}
	return items, true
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
	s.setRaw(DataComponentBundleContents, func(value *Buffer) {
		value.PutBundleContents(items)
	})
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
