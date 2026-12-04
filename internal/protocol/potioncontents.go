package protocol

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
	r, ok := s.rawReader(DataComponentPotionContents)
	if !ok {
		return PotionContents{}, false
	}
	contents, ok := readPotionContents(r)
	if !ok {
		return PotionContents{}, false
	}
	return contents, true
}

func (s *ItemStack) SetPotionContents(contents PotionContents) {
	s.setRaw(DataComponentPotionContents, func(value *Buffer) {
		value.PutPotionContents(contents)
	})
}

func (s *ItemStack) SetPotion(potion int32) {
	s.setRaw(DataComponentPotionContents, func(value *Buffer) {
		value.PutBool(true)
		value.PutVarInt(potion)
		value.PutBool(false) // the custom colour
		value.PutVarInt(0)   // the custom effects
		value.PutBool(false) // the custom name
	})
}

func (s ItemStack) PotionDurationScaleOf() float32 {
	if scale, ok := s.PotionDurationScale(); ok {
		return scale
	}
	return 1
}

func (s ItemStack) PotionDurationScale() (float32, bool) {
	r, ok := s.rawReader(DataComponentPotionDurationScale)
	if !ok {
		return 0, false
	}
	scale := r.ReadF32()
	return scale, r.Err() == nil
}

func (s *ItemStack) SetPotionDurationScale(scale float32) {
	s.setRaw(DataComponentPotionDurationScale, func(value *Buffer) {
		value.PutF32(scale)
	})
}

type StewEffect struct {
	Effect, Duration int32
}

func (s ItemStack) SuspiciousStewEffectsOf() []StewEffect {
	r, ok := s.rawReader(DataComponentSuspiciousStew)
	if !ok {
		return nil
	}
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

func (s *ItemStack) SetSuspiciousStewEffects(effects []StewEffect) {
	s.setRaw(DataComponentSuspiciousStew, func(value *Buffer) {
		value.PutVarInt(int32(len(effects)))
		for _, e := range effects {
			value.PutVarInt(e.Effect)
			value.PutVarInt(e.Duration)
		}
	})
}

var ItemOminousBottleAmplifier func(item int32) (int32, bool)

func (s ItemStack) OminousBottleAmplifier() (int32, bool) {
	if s.Removes(DataComponentOminousBottleAmplifier) {
		return 0, false
	}
	if r, ok := s.rawReader(DataComponentOminousBottleAmplifier); ok {
		v := r.ReadVarInt()
		return v, r.Err() == nil
	}
	if ItemOminousBottleAmplifier != nil {
		return ItemOminousBottleAmplifier(s.ItemID)
	}
	return 0, false
}

func (s *ItemStack) SetOminousBottleAmplifier(amplifier int32) {
	s.setRaw(DataComponentOminousBottleAmplifier, func(value *Buffer) {
		value.PutVarInt(amplifier)
	})
}
