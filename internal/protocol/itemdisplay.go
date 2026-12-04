package protocol

import "slices"

const maxHiddenComponents = 256

func (s *ItemStack) SetItemName(name Text) {
	var value Buffer
	value.PutText(name)
	s.Raw = slices.Clone(s.Raw)
	s.putRaw(RawComponent{Type: DataComponentItemName, Data: value.Bytes()})
}

func (s *ItemStack) SetRarity(rarity int32) {
	var value Buffer
	value.PutVarInt(rarity)
	s.Raw = slices.Clone(s.Raw)
	s.putRaw(RawComponent{Type: DataComponentRarity, Data: value.Bytes()})
}

func (s ItemStack) RarityOf() (int32, bool) {
	for _, raw := range s.Raw {
		if raw.Type == DataComponentRarity {
			r := NewReader(raw.Data)
			rarity := r.ReadVarInt()
			return rarity, r.Err() == nil && r.Remaining() == 0
		}
	}
	return 0, false
}

func (s *ItemStack) SetHiddenTooltipComponents(components ...int32) {
	var value Buffer
	value.PutBool(false)
	value.PutVarInt(int32(len(components)))
	for _, id := range components {
		value.PutVarInt(id)
	}
	s.Raw = slices.Clone(s.Raw)
	s.putRaw(RawComponent{Type: DataComponentTooltipDisplay, Data: value.Bytes()})
}

func readTooltipDisplay(r *Reader) bool {
	r.ReadBool()
	n := r.ReadVarInt()
	if r.Err() != nil || n < 0 || n > maxHiddenComponents {
		return false
	}
	for range n {
		r.ReadVarInt()
	}
	return r.Err() == nil
}

func (s ItemStack) ItemNameOf() (Text, bool) {
	for _, raw := range s.Raw {
		if raw.Type == DataComponentItemName {
			r := NewReader(raw.Data)
			text, ok := ReadText(r)
			return text, ok && r.Remaining() == 0
		}
	}
	return Text{}, false
}

func (s *ItemStack) SetItemModel(model string) { s.setIdentifier(DataComponentItemModel, model) }

func (s ItemStack) ItemModelOf() (string, bool) { return s.identifierOf(DataComponentItemModel) }

func (s *ItemStack) SetTooltipStyle(style string) { s.setIdentifier(DataComponentTooltipStyle, style) }

func (s ItemStack) TooltipStyleOf() (string, bool) { return s.identifierOf(DataComponentTooltipStyle) }

func (s *ItemStack) setIdentifier(component int32, id string) {
	var value Buffer
	value.PutString(id)
	s.Raw = slices.Clone(s.Raw)
	s.putRaw(RawComponent{Type: component, Data: value.Bytes()})
}

func (s ItemStack) identifierOf(component int32) (string, bool) {
	for _, raw := range s.Raw {
		if raw.Type == component {
			r := NewReader(raw.Data)
			id := r.ReadString(32767)
			return id, r.Err() == nil && r.Remaining() == 0
		}
	}
	return "", false
}

func (s ItemStack) BreakSoundOf() (SoundHolder, bool) {
	for _, raw := range s.Raw {
		if raw.Type != DataComponentBreakSound {
			continue
		}
		r := NewReader(raw.Data)
		h, ok := readSoundHolder(r)
		return h, ok && r.Remaining() == 0
	}
	return SoundHolder{}, false
}
