package protocol

type Fireworks struct {
	FlightDuration int32
	Explosions     int32
}

func (s ItemStack) FireworksOf() (Fireworks, bool) {
	r, ok := s.rawReader(DataComponentFireworks)
	if !ok {
		return Fireworks{}, false
	}
	fireworks := Fireworks{
		FlightDuration: r.ReadVarInt(),
		Explosions:     r.ReadVarInt(),
	}
	if r.Err() != nil || fireworks.Explosions < 0 {
		return Fireworks{}, false
	}
	return fireworks, true
}

func (s ItemStack) FireworksComponentOf() (flight int32, explosions []FireworkExplosion, ok bool) {
	r, ok := s.rawReader(DataComponentFireworks)
	if !ok {
		return 0, nil, false
	}
	return readFireworksValue(r)
}

type FireworkExplosion struct {
	Shape              int32
	Colors, FadeColors []int32
	Trail, Twinkle     bool
}

func (e FireworkExplosion) Put(b *Buffer) {
	b.PutVarInt(e.Shape)
	for _, colours := range [][]int32{e.Colors, e.FadeColors} {
		b.PutVarInt(int32(len(colours)))
		for _, c := range colours {
			b.PutI32(c)
		}
	}
	b.PutBool(e.Trail)
	b.PutBool(e.Twinkle)
}

func (e FireworkExplosion) RawComponent() RawComponent {
	var b Buffer
	e.Put(&b)
	return RawComponent{Type: DataComponentFireworkExplosion, Data: b.Bytes()}
}

func (s ItemStack) FireworkExplosionOf() (FireworkExplosion, bool) {
	r, ok := s.rawReader(DataComponentFireworkExplosion)
	if !ok {
		return FireworkExplosion{}, false
	}
	return readFireworkExplosion(r)
}

func FireworksRawComponent(flight int32, explosions []FireworkExplosion) RawComponent {
	var b Buffer
	b.PutVarInt(flight)
	b.PutVarInt(int32(len(explosions)))
	for _, e := range explosions {
		e.Put(&b)
	}
	return RawComponent{Type: DataComponentFireworks, Data: b.Bytes()}
}

func readFireworkExplosion(r *Reader) (FireworkExplosion, bool) {
	e := FireworkExplosion{Shape: r.ReadVarInt()}
	for _, list := range []*[]int32{&e.Colors, &e.FadeColors} {
		n := r.ReadVarInt()
		if r.Err() != nil || n < 0 {
			return FireworkExplosion{}, false
		}
		for range n {
			c := r.ReadI32()
			if r.Err() != nil {
				return FireworkExplosion{}, false
			}
			*list = append(*list, c)
		}
	}
	e.Trail, e.Twinkle = r.ReadBool(), r.ReadBool()
	return e, r.Err() == nil
}
