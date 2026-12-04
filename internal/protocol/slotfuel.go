package protocol

import "strings"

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
	for _, raw := range s.Raw {
		if raw.Type == component {
			r := NewReader(raw.Data)
			c, ok := readFuel(r)
			return c, ok && r.Remaining() == 0
		}
	}
	return FuelComponent{}, false
}

func (s ItemStack) CookingFuelOf() (FuelComponent, bool) {
	return s.fuelOf(DataComponentCookingFuel)
}

func (s *ItemStack) SetCookingFuel(c FuelComponent) { s.putRaw(c.raw(DataComponentCookingFuel)) }

func (s ItemStack) BrewingFuelOf() (FuelComponent, bool) {
	return s.fuelOf(DataComponentBrewingFuel)
}

func (s *ItemStack) SetBrewingFuel(c FuelComponent) { s.putRaw(c.raw(DataComponentBrewingFuel)) }
