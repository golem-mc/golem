package protocol

type ConsumableComponent struct {
	Seconds      float32
	Animation    int32
	Sound        SoundHolder
	HasParticles bool
	Effects      []ConsumeEffectComponent
}

type ConsumeEffectComponent struct {
	Type        int32
	Effects     []PotionEffectSpec
	Probability float32
	Remove      []int32
	Diameter    float32
	Directional bool
	Sound       SoundHolder
}

const (
	ConsumeEffectApplyEffects int32 = iota
	ConsumeEffectRemoveEffects
	ConsumeEffectClearAllEffects
	ConsumeEffectTeleportRandomly
	ConsumeEffectPlaySound
)

const itemUseAnimationCount = 12

const ItemUseAnimationDrink = 2

type FoodComponent struct {
	Nutrition    int32
	Saturation   float32
	CanAlwaysEat bool
}

func PutSoundHolder(b *Buffer, h SoundHolder) {
	if h.Name == "" && h.ID >= 0 {
		b.PutVarInt(h.ID + 1)
		return
	}
	b.PutVarInt(0)
	b.PutString(h.Name)
	b.PutBool(h.HasRange)
	if h.HasRange {
		b.PutF32(h.Range)
	}
}

func readConsumeEffect(r *Reader) (ConsumeEffectComponent, bool) {
	e := ConsumeEffectComponent{Type: r.ReadVarInt()}
	if r.Err() != nil {
		return e, false
	}
	switch e.Type {
	case ConsumeEffectApplyEffects:
		count := r.ReadVarInt()
		if r.Err() != nil || count < 0 || int(count) > r.Remaining()/8 {
			return e, false
		}
		for range count {
			id := r.ReadVarInt()
			if r.Err() != nil || id < 0 || id >= RegistrySizeMobEffect {
				return e, false
			}
			spec, ok := readPotionEffect(r, id, 0)
			if !ok {
				return e, false
			}
			e.Effects = append(e.Effects, spec)
		}
		e.Probability = r.ReadF32()
	case ConsumeEffectRemoveEffects:
		n := r.ReadVarInt()
		if r.Err() != nil || n <= 0 {
			return e, false
		}
		if int(n-1) > r.Remaining() {
			return e, false
		}
		e.Remove = make([]int32, 0, n-1)
		for range n - 1 {
			id := r.ReadVarInt()
			if r.Err() != nil || id < 0 || id >= RegistrySizeMobEffect {
				return e, false
			}
			e.Remove = append(e.Remove, id)
		}
	case ConsumeEffectClearAllEffects:
	case ConsumeEffectTeleportRandomly:
		e.Diameter = r.ReadF32()
		e.Directional = r.ReadBool()
	case ConsumeEffectPlaySound:
		sound, ok := readSoundHolder(r)
		if !ok {
			return e, false
		}
		e.Sound = sound
	default:
		return e, false
	}
	return e, r.Err() == nil
}

func putConsumeEffect(b *Buffer, e ConsumeEffectComponent) {
	b.PutVarInt(e.Type)
	switch e.Type {
	case ConsumeEffectApplyEffects:
		b.PutVarInt(int32(len(e.Effects)))
		for i := range e.Effects {
			b.PutVarInt(e.Effects[i].ID)
			putPotionEffectChain(b, &e.Effects[i])
		}
		b.PutF32(e.Probability)
	case ConsumeEffectRemoveEffects:
		b.PutVarInt(int32(len(e.Remove)) + 1)
		for _, id := range e.Remove {
			b.PutVarInt(id)
		}
	case ConsumeEffectTeleportRandomly:
		b.PutF32(e.Diameter)
		b.PutBool(e.Directional)
	case ConsumeEffectPlaySound:
		PutSoundHolder(b, e.Sound)
	}
}

func readConsumable(r *Reader) (ConsumableComponent, bool) {
	c := ConsumableComponent{Seconds: r.ReadF32(), Animation: r.ReadVarInt()}
	if r.Err() != nil || c.Animation < 0 || c.Animation >= itemUseAnimationCount {
		return ConsumableComponent{}, false
	}
	var ok bool
	if c.Sound, ok = readSoundHolder(r); !ok {
		return ConsumableComponent{}, false
	}
	c.HasParticles = r.ReadBool()
	count := r.ReadVarInt()
	if r.Err() != nil || count < 0 || int(count) > r.Remaining() {
		return ConsumableComponent{}, false
	}
	for range count {
		e, ok := readConsumeEffect(r)
		if !ok {
			return ConsumableComponent{}, false
		}
		c.Effects = append(c.Effects, e)
	}
	return c, r.Err() == nil
}

func readFood(r *Reader) (FoodComponent, bool) {
	f := FoodComponent{Nutrition: r.ReadVarInt(), Saturation: r.ReadF32(), CanAlwaysEat: r.ReadBool()}
	return f, r.Err() == nil
}

func (s ItemStack) ConsumableOf() (ConsumableComponent, bool) {
	for _, raw := range s.Raw {
		if raw.Type != DataComponentConsumable {
			continue
		}
		r := NewReader(raw.Data)
		c, ok := readConsumable(r)
		return c, ok && r.Remaining() == 0
	}
	return ConsumableComponent{}, false
}

func (s ItemStack) FoodOf() (FoodComponent, bool) {
	for _, raw := range s.Raw {
		if raw.Type != DataComponentFood {
			continue
		}
		r := NewReader(raw.Data)
		f, ok := readFood(r)
		return f, ok && r.Remaining() == 0
	}
	return FoodComponent{}, false
}

func (s *ItemStack) SetConsumable(c ConsumableComponent) {
	var value Buffer
	value.PutF32(c.Seconds)
	value.PutVarInt(c.Animation)
	PutSoundHolder(&value, c.Sound)
	value.PutBool(c.HasParticles)
	value.PutVarInt(int32(len(c.Effects)))
	for _, e := range c.Effects {
		putConsumeEffect(&value, e)
	}
	s.Raw = append([]RawComponent(nil), s.Raw...)
	s.putRaw(RawComponent{Type: DataComponentConsumable, Data: value.Bytes()})
}

func (s *ItemStack) SetFood(f FoodComponent) {
	var value Buffer
	value.PutVarInt(f.Nutrition)
	value.PutF32(f.Saturation)
	value.PutBool(f.CanAlwaysEat)
	s.Raw = append([]RawComponent(nil), s.Raw...)
	s.putRaw(RawComponent{Type: DataComponentFood, Data: value.Bytes()})
}

func (s ItemStack) UseRemainderOf() (ItemStack, bool) {
	for _, raw := range s.Raw {
		if raw.Type == DataComponentUseRemainder {
			r := NewReader(raw.Data)
			item, ok := readItemTemplate(r, 0)
			return item, ok && r.Remaining() == 0
		}
	}
	return ItemStack{}, false
}

func (s *ItemStack) SetUseRemainder(item ItemStack) {
	if item.Empty() {
		return
	}
	var value Buffer
	value.PutItemTemplate(item)
	s.Raw = append([]RawComponent(nil), s.Raw...)
	s.putRaw(RawComponent{Type: DataComponentUseRemainder, Data: value.Bytes()})
}

type UseCooldownComponent struct {
	Seconds float32
	Group   string
}

func readUseCooldown(r *Reader) (UseCooldownComponent, bool) {
	c := UseCooldownComponent{Seconds: r.ReadF32()}
	if r.ReadBool() {
		c.Group = r.ReadString(32767)
		if r.Err() != nil || !ValidIdentifier(c.Group) {
			return c, false
		}
	}
	return c, r.Err() == nil
}

func (s ItemStack) UseCooldownOf() (UseCooldownComponent, bool) {
	for _, raw := range s.Raw {
		if raw.Type != DataComponentUseCooldown {
			continue
		}
		r := NewReader(raw.Data)
		c, ok := readUseCooldown(r)
		return c, ok && r.Remaining() == 0
	}
	return UseCooldownComponent{}, false
}

func (s *ItemStack) SetUseCooldown(c UseCooldownComponent) {
	var value Buffer
	value.PutF32(c.Seconds)
	value.PutBool(c.Group != "")
	if c.Group != "" {
		value.PutString(c.Group)
	}
	s.Raw = append([]RawComponent(nil), s.Raw...)
	s.putRaw(RawComponent{Type: DataComponentUseCooldown, Data: value.Bytes()})
}
