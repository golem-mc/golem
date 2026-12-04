package protocol

import "strings"

// FuelComponent is a cooking_fuel (Count = burn_time) or brewing_fuel
// (Count = uses) component: a resolvable int and a resolvable float, each an
// inline number or a context provider key. An empty provider selects the
// number.
// vanilla: CookingFuel, BrewingFuel, ResolvableInt, ResolvableFloat
type FuelComponent struct {
	Count         int32
	CountProvider string
	Speed         float32
	SpeedProvider string
}

func readResolvable(r *Reader, number func(), provider *string) bool {
	if r.ReadBool() {
		number()
		return r.Err() == nil
	}
	*provider = r.ReadString(32767)
	if !ValidIdentifier(*provider) {
		return false
	}
	if !strings.ContainsRune(*provider, ':') {
		*provider = "minecraft:" + *provider
	}
	return r.Err() == nil
}

func readFuel(r *Reader) (FuelComponent, bool) {
	var c FuelComponent
	if !readResolvable(r, func() { c.Count = r.ReadI32() }, &c.CountProvider) {
		return c, false
	}
	ok := readResolvable(r, func() { c.Speed = r.ReadF32() }, &c.SpeedProvider)
	return c, ok
}

func (c FuelComponent) raw(component int32) RawComponent {
	var b Buffer
	b.PutBool(c.CountProvider == "")
	if c.CountProvider == "" {
		b.PutI32(c.Count)
	} else {
		b.PutString(c.CountProvider)
	}
	b.PutBool(c.SpeedProvider == "")
	if c.SpeedProvider == "" {
		b.PutF32(c.Speed)
	} else {
		b.PutString(c.SpeedProvider)
	}
	return RawComponent{Type: component, Data: b.Bytes()}
}

func (s ItemStack) fuelOf(component int32) (FuelComponent, bool) {
	r, ok := s.rawReader(component)
	if !ok {
		return FuelComponent{}, false
	}
	c, ok := readFuel(r)
	return c, ok && r.Remaining() == 0
}

func (s ItemStack) CookingFuelOf() (FuelComponent, bool) {
	return s.fuelOf(DataComponentCookingFuel)
}

func (s *ItemStack) SetCookingFuel(c FuelComponent) { s.SetRaw(c.raw(DataComponentCookingFuel)) }

func (s ItemStack) BrewingFuelOf() (FuelComponent, bool) {
	return s.fuelOf(DataComponentBrewingFuel)
}

func (s *ItemStack) SetBrewingFuel(c FuelComponent) { s.SetRaw(c.raw(DataComponentBrewingFuel)) }

// MaxStackSizeRange is the bounds of a max_stack_size value.
// vanilla: DataComponents.MAX_STACK_SIZE, ExtraCodecs.intRange(1, 99)
const (
	MinMaxStackSize = 1
	MaxMaxStackSize = 99
)

func readMaxStackSize(r *Reader) (int32, bool) {
	n := r.ReadVarInt()
	return n, r.Err() == nil && n >= MinMaxStackSize && n <= MaxMaxStackSize
}

func (s ItemStack) MaxStackSizeOf() (int32, bool) {
	r, ok := s.rawReader(DataComponentMaxStackSize)
	if !ok {
		return 0, false
	}
	n, ok := readMaxStackSize(r)
	return n, ok && r.Remaining() == 0
}

func (s *ItemStack) SetMaxStackSize(n int32) {
	s.setRaw(DataComponentMaxStackSize, func(b *Buffer) {
		b.PutVarInt(n)
	})
}

// AttackRangeComponent is a stack's own minecraft:attack_range, in blocks.
// vanilla: AttackRange.STREAM_CODEC
type AttackRangeComponent struct {
	MinReach, MaxReach                 float32
	MinCreativeReach, MaxCreativeReach float32
	HitboxMargin                       float32
	MobFactor                          float32
}

// readAttackRange reads the six floats of AttackRange.STREAM_CODEC.
func readAttackRange(r *Reader) (AttackRangeComponent, bool) {
	a := AttackRangeComponent{
		MinReach: r.ReadF32(), MaxReach: r.ReadF32(),
		MinCreativeReach: r.ReadF32(), MaxCreativeReach: r.ReadF32(),
		HitboxMargin: r.ReadF32(), MobFactor: r.ReadF32(),
	}
	return a, r.Err() == nil && finite(a.MinReach, a.MaxReach, a.MinCreativeReach, a.MaxCreativeReach, a.HitboxMargin, a.MobFactor)
}

func (s ItemStack) AttackRangeOf() (AttackRangeComponent, bool) {
	r, ok := s.rawReader(DataComponentAttackRange)
	if !ok {
		return AttackRangeComponent{}, false
	}
	a, ok := readAttackRange(r)
	return a, ok && r.Remaining() == 0
}

func (s *ItemStack) SetAttackRange(a AttackRangeComponent) {
	s.setRaw(DataComponentAttackRange, func(value *Buffer) {
		value.PutF32(a.MinReach)
		value.PutF32(a.MaxReach)
		value.PutF32(a.MinCreativeReach)
		value.PutF32(a.MaxCreativeReach)
		value.PutF32(a.HitboxMargin)
		value.PutF32(a.MobFactor)
	})
}

// CompostableComponent is a stack's compostable layers: a constant or a
// context_int_provider key. An empty Provider selects Layers.
// vanilla: Compostable, ResolvableInt
type CompostableComponent struct {
	Layers   int32
	Provider string
}

func readCompostable(r *Reader) (CompostableComponent, bool) {
	var c CompostableComponent
	if r.ReadBool() {
		c.Layers = r.ReadI32()
	} else {
		c.Provider = r.ReadString(32767)
		if !ValidIdentifier(c.Provider) {
			return c, false
		}
		if !strings.ContainsRune(c.Provider, ':') {
			c.Provider = "minecraft:" + c.Provider
		}
	}
	return c, r.Err() == nil
}

func (s ItemStack) CompostableOf() (CompostableComponent, bool) {
	r, ok := s.rawReader(DataComponentCompostable)
	if !ok {
		return CompostableComponent{}, false
	}
	c, ok := readCompostable(r)
	return c, ok && r.Remaining() == 0
}

func (s *ItemStack) SetCompostable(c CompostableComponent) {
	s.setRaw(DataComponentCompostable, func(b *Buffer) {
		b.PutBool(c.Provider == "")
		if c.Provider == "" {
			b.PutI32(c.Layers)
		} else {
			b.PutString(c.Provider)
		}
	})
}
