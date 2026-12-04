package protocol

func (s *ItemStack) SetSulfurCubeContent(item ItemStack) {
	if item.Empty() {
		return
	}
	s.setRaw(DataComponentSulfurCubeContent, func(b *Buffer) {
		b.PutItemTemplate(item)
	})
}

func (s ItemStack) SulfurCubeContent() (ItemStack, bool) {
	r, ok := s.rawReader(DataComponentSulfurCubeContent)
	if !ok {
		return ItemStack{}, false
	}
	item, ok := readItemTemplate(r, 0)
	return item, ok && r.Remaining() == 0
}

func (r *Reader) ReadItemTemplate() (ItemStack, bool) {
	return readItemTemplate(r, 0)
}

func readItemTemplate(r *Reader, depth int) (ItemStack, bool) {
	item, count := r.ReadVarInt(), r.ReadVarInt()
	if r.Err() != nil || item <= 0 || item >= RegistrySizeItem || count < 1 {
		return ItemStack{}, false
	}
	return readSlotPatch(r, ItemStack{ItemID: item, Count: count}, depth+1)
}
