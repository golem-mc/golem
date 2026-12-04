package protocol

func (s ItemStack) BlockTransformerOf() (int32, bool) {
	r, ok := s.rawReader(DataComponentBlockTransformer)
	if !ok {
		return 0, false
	}
	id := r.ReadVarInt()
	return id, r.Err() == nil && r.Remaining() == 0 && id >= 0 && id < RegistrySizeBlockTransformer
}

func (s *ItemStack) SetBlockTransformer(id int32) {
	s.setRaw(DataComponentBlockTransformer, func(value *Buffer) {
		value.PutVarInt(id)
	})
}
