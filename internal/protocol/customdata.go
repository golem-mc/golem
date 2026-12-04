package protocol

import (
	"slices"

	"github.com/golem-mc/golem/nbt"
)

func (s *ItemStack) SetCustomData(tag nbt.Compound) {
	s.SetCustomDataTag(tag)
}

func (s *ItemStack) SetCustomDataTag(tag nbt.CompoundTag) {
	if tag == nil || len(tag.Entries()) == 0 {
		s.dropRaw(DataComponentCustomData)
		return
	}
	data, err := nbt.EncodeNetwork(tag)
	if err != nil {
		return
	}
	s.Raw = slices.Clone(s.Raw)
	s.putRaw(RawComponent{Type: DataComponentCustomData, Data: data})
}

func (s ItemStack) CustomData() nbt.Compound {
	if tag := s.CustomDataTag(); tag != nil {
		return nbt.PlainCopy(tag).(nbt.Compound)
	}
	return nil
}

func (s ItemStack) CustomDataTag() nbt.CompoundTag {
	for _, raw := range s.Raw {
		if raw.Type != DataComponentCustomData {
			continue
		}
		tag, _, err := nbt.DecodeNetworkOrdered(raw.Data)
		if c, ok := tag.(nbt.CompoundTag); ok && err == nil {
			return c
		}
	}
	return nil
}
