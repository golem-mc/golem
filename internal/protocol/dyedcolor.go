package protocol

import "slices"

func readDyedColor(r *Reader) bool {
	r.ReadI32()
	return r.Err() == nil
}

func (s *ItemStack) SetDyedColor(rgb int32) {
	var value Buffer
	value.PutI32(rgb)
	s.Raw = slices.Clone(s.Raw)
	s.putRaw(RawComponent{Type: DataComponentDyedColor, Data: value.Bytes()})
}

func (s ItemStack) HasDyedColor() bool {
	for _, raw := range s.Raw {
		if raw.Type == DataComponentDyedColor {
			return true
		}
	}
	return false
}

func (s *ItemStack) RemoveDyedColor() { s.dropRaw(DataComponentDyedColor) }

func (s *ItemStack) RemoveLastBannerPattern() bool {
	for i, raw := range s.Raw {
		if raw.Type != DataComponentBannerPatterns {
			continue
		}
		r := NewReader(raw.Data)
		count := r.ReadVarInt()
		if r.Err() != nil || count <= 0 {
			return false
		}
		layersStart, lastStart := len(raw.Data)-r.Remaining(), 0
		for range count {
			lastStart = len(raw.Data) - r.Remaining()
			if pattern := r.ReadVarInt(); pattern == 0 {
				readIdentifier(r)
				r.ReadString(32767)
			}
			r.ReadVarInt()
			if r.Err() != nil {
				return false
			}
		}
		s.Raw = slices.Clone(s.Raw)
		if count == 1 {
			s.dropRaw(DataComponentBannerPatterns)
			return true
		}
		var out Buffer
		out.PutVarInt(count - 1)
		out.PutRaw(raw.Data[layersStart:lastStart])
		s.Raw[i] = RawComponent{Type: DataComponentBannerPatterns, Data: out.Bytes()}
		return true
	}
	return false
}

func (s ItemStack) DyedColorOf() (int32, bool) {
	for _, raw := range s.Raw {
		if raw.Type != DataComponentDyedColor {
			continue
		}
		r := NewReader(raw.Data)
		rgb := r.ReadI32()
		if r.Err() != nil || r.Remaining() != 0 {
			return 0, false
		}
		return rgb, true
	}
	return 0, false
}
