package protocol

// The minecraft:bundle_contents component is one of the unmodelled ones this
// server keeps as the bytes it arrived in, but the click path has to fill and
// empty a bundle, so its value is decoded and written here.

// BundleContentsOf returns the items a stack's minecraft:bundle_contents patch
// holds; false when the component is absent from the patch.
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

// BundleContents returns the items a bundle stack holds, decoding the
// minecraft:bundle_contents component it keeps as bytes. A bundle with no
// component holds nothing: the component is absent when it is the item's own
// default.
func (s ItemStack) BundleContents() []ItemStack {
	items, _ := s.BundleContentsOf()
	return items
}

// SetBundleContents replaces the items a bundle stack holds, storing them as
// the minecraft:bundle_contents component; an empty list resets the component
// to its default.
func (s *ItemStack) SetBundleContents(items []ItemStack) {
	s.SetBundleContentsPatch(items, false)
}

// SetBundleContentsPatch replaces the minecraft:bundle_contents patch, keeping
// an explicit empty patch when keepEmpty is true and otherwise resetting to
// the item's default.
func (s *ItemStack) SetBundleContentsPatch(items []ItemStack, keepEmpty bool) {
	if len(items) == 0 && !keepEmpty {
		s.ResetComponent(DataComponentBundleContents)
		return
	}
	s.SetExplicitBundleContents(items)
}

// SetExplicitBundleContents writes minecraft:bundle_contents onto the stack,
// retaining an empty list as an explicit component patch.
func (s *ItemStack) SetExplicitBundleContents(items []ItemStack) {
	s.setRaw(DataComponentBundleContents, func(value *Buffer) {
		value.PutBundleContents(items)
	})
}

// PutBundleContents writes a minecraft:bundle_contents value: the items a
// bundle holds, each the template a slot inside a component travels as — the
// item, the count and the component patch.
// vanilla: BundleContents.STREAM_CODEC
func (b *Buffer) PutBundleContents(items []ItemStack) {
	b.PutVarInt(int32(len(items)))
	for _, item := range items {
		b.PutItemTemplate(item)
	}
}

// PutItemTemplate writes an item's ID, count and component patch.
// vanilla: ItemStackTemplate.STREAM_CODEC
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
