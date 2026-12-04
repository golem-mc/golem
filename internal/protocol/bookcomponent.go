package protocol

func (s ItemStack) BookPages() (int, bool) {
	for _, raw := range s.Raw {
		r := NewReader(raw.Data)
		switch raw.Type {
		case DataComponentWrittenBookContent:
			r.ReadString(32)
			if r.ReadBool() {
				r.ReadString(32)
			}
			r.ReadString(32767)
			r.ReadVarInt()
		case DataComponentWritableBookContent:
		default:
			continue
		}
		pages := r.ReadVarInt()
		if r.Err() != nil || pages < 0 {
			return 0, false
		}
		return int(pages), true
	}
	return 0, false
}
