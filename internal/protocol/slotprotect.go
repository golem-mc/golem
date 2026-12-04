package protocol

func readDeathProtection(r *Reader) ([]ConsumeEffectComponent, bool) {
	count := r.ReadVarInt()
	if r.Err() != nil || count < 0 || int(count) > r.Remaining() {
		return nil, false
	}
	effects := make([]ConsumeEffectComponent, 0, count)
	for range count {
		e, ok := readConsumeEffect(r)
		if !ok {
			return nil, false
		}
		effects = append(effects, e)
	}
	return effects, r.Err() == nil
}

func (s ItemStack) HasGlider() bool {
	_, ok := s.rawComponent(DataComponentGlider)
	return ok
}

func (s *ItemStack) SetGlider() {
	s.SetRaw(RawComponent{Type: DataComponentGlider})
}

func (s ItemStack) DeathProtectionOf() ([]ConsumeEffectComponent, bool) {
	r, ok := s.rawReader(DataComponentDeathProtection)
	if !ok {
		return nil, false
	}
	effects, ok := readDeathProtection(r)
	return effects, ok && r.Remaining() == 0
}

func (s *ItemStack) SetDeathProtection(effects []ConsumeEffectComponent) {
	s.setRaw(DataComponentDeathProtection, func(value *Buffer) {
		value.PutVarInt(int32(len(effects)))
		for _, e := range effects {
			putConsumeEffect(value, e)
		}
	})
}

var DamageTypeTagIndex func(string) uint16

type damageComponents struct {
	blocks    BlocksAttacksComponent
	resistant DamageSetComponent
	valid     bool
}

func (raw *RawComponent) decodeDamageComponents() {
	if raw.Type != DataComponentDamageResistant && raw.Type != DataComponentBlocksAttacks {
		return
	}
	r := NewReader(raw.Data)
	d := new(damageComponents)
	if raw.Type == DataComponentDamageResistant {
		d.resistant, d.valid = readDamageTypes(r)
	} else {
		d.blocks, d.valid = readBlocksAttacks(r)
	}
	d.valid = d.valid && r.Remaining() == 0
	raw.damage = d
}

func (s ItemStack) DamageResistantOf() (DamageSetComponent, bool) {
	raw, ok := s.rawComponent(DataComponentDamageResistant)
	if !ok {
		return DamageSetComponent{}, false
	}
	if raw.damage != nil {
		return raw.damage.resistant.clone(), raw.damage.valid
	}
	r := NewReader(raw.Data)
	set, ok := readDamageTypes(r)
	return set, ok && r.Remaining() == 0
}

func (s *ItemStack) SetDamageResistant(set DamageSetComponent) {
	s.setRaw(DataComponentDamageResistant, func(value *Buffer) {
		putDamageTypes(value, set)
	})
}
