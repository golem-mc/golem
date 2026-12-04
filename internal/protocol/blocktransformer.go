package protocol

// BlockTransformerOf returns the built-in block_transformer holder's registry ID.
func (s ItemStack) BlockTransformerOf() (int32, bool) {
	r, ok := s.rawReader(DataComponentBlockTransformer)
	if !ok {
		return 0, false
	}
	id := r.ReadVarInt()
	return id, r.Err() == nil && r.Remaining() == 0 && id >= 0 && id < RegistrySizeBlockTransformer
}

// SetBlockTransformer sets a built-in block_transformer registry reference.
// vanilla: BlockTransformer.STREAM_CODEC
func (s *ItemStack) SetBlockTransformer(id int32) {
	s.setRaw(DataComponentBlockTransformer, func(value *Buffer) {
		value.PutVarInt(id)
	})
}
