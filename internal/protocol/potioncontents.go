package protocol

import "slices"

type PotionContents struct {
	Potion        int32
	CustomColor   *int32
	CustomEffects []PotionEffectSpec
	CustomName    *string
}

const NoPotion = -1

type PotionEffectSpec struct {
	ID                               int32
	Amplifier, Duration              int32
	Ambient, ShowParticles, ShowIcon bool
	Hidden                           *PotionEffectSpec
}

func (s ItemStack) PotionContentsOf() (PotionContents, bool) {
	for _, raw := range s.Raw {
		if raw.Type != DataComponentPotionContents {
			continue
		}
		contents, ok := readPotionContents(NewReader(raw.Data))
		if !ok {
			return PotionContents{}, false
		}
		return contents, true
	}
	return PotionContents{}, false
}

func (s *ItemStack) SetPotionContents(contents PotionContents) {
	var value Buffer
	value.PutPotionContents(contents)
	s.putRaw(RawComponent{Type: DataComponentPotionContents, Data: value.Bytes()})
}

func (s *ItemStack) SetPotion(potion int32) {
	var value Buffer
	value.PutBool(true)
	value.PutVarInt(potion)
	value.PutBool(false)
	value.PutVarInt(0)
	value.PutBool(false)
	s.putRaw(RawComponent{Type: DataComponentPotionContents, Data: value.Bytes()})
}

func (s ItemStack) PotionDurationScaleOf() float32 {
	if scale, ok := s.PotionDurationScale(); ok {
		return scale
	}
	return 1
}

func (s ItemStack) PotionDurationScale() (float32, bool) {
	for _, raw := range s.Raw {
		if raw.Type != DataComponentPotionDurationScale {
			continue
		}
		r := NewReader(raw.Data)
		scale := r.ReadF32()
		return scale, r.Err() == nil
	}
	return 0, false
}

func (s *ItemStack) SetPotionDurationScale(scale float32) {
	var value Buffer
	value.PutF32(scale)
	s.Raw = slices.Clone(s.Raw)
	s.putRaw(RawComponent{Type: DataComponentPotionDurationScale, Data: value.Bytes()})
}

type StewEffect struct {
	Effect, Duration int32
}

func (s ItemStack) SuspiciousStewEffectsOf() []StewEffect {
	for _, raw := range s.Raw {
		if raw.Type != DataComponentSuspiciousStew {
			continue
		}
		r := NewReader(raw.Data)
		n := r.ReadVarInt()
		var out []StewEffect
		for range n {
			e := StewEffect{Effect: r.ReadVarInt(), Duration: r.ReadVarInt()}
			if r.Err() != nil {
				return nil
			}
			out = append(out, e)
		}
		return out
	}
	return nil
}

func (s *ItemStack) SetSuspiciousStewEffects(effects []StewEffect) {
	var value Buffer
	value.PutVarInt(int32(len(effects)))
	for _, e := range effects {
		value.PutVarInt(e.Effect)
		value.PutVarInt(e.Duration)
	}
	s.Raw = slices.Clone(s.Raw)
	s.putRaw(RawComponent{Type: DataComponentSuspiciousStew, Data: value.Bytes()})
}

var ItemOminousBottleAmplifier func(item int32) (int32, bool)

func (s ItemStack) OminousBottleAmplifier() (int32, bool) {
	if s.Removes(DataComponentOminousBottleAmplifier) {
		return 0, false
	}
	for _, raw := range s.Raw {
		if raw.Type != DataComponentOminousBottleAmplifier {
			continue
		}
		r := NewReader(raw.Data)
		v := r.ReadVarInt()
		return v, r.Err() == nil
	}
	if ItemOminousBottleAmplifier != nil {
		return ItemOminousBottleAmplifier(s.ItemID)
	}
	return 0, false
}

func (s *ItemStack) SetOminousBottleAmplifier(amplifier int32) {
	var value Buffer
	value.PutVarInt(amplifier)
	s.Raw = slices.Clone(s.Raw)
	s.putRaw(RawComponent{Type: DataComponentOminousBottleAmplifier, Data: value.Bytes()})
}
