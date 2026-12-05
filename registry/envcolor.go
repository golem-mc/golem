package registry

// EnvColor is a colour attribute's red, green, blue and alpha; an RGB colour's alpha is 1.
type EnvColor [4]float32

// EnvColorOp is a colour attribute modifier.
type EnvColorOp uint8

const (
	EnvColorOverride EnvColorOp = iota
	EnvColorAlphaBlend
	EnvColorAdd
	EnvColorSubtract
	EnvColorMultiply
	EnvColorBlendToGray
)

// EnvColorEntry is a colour modifier with its argument; blend_to_gray's brightness and factor are Arg[0] and Arg[1].
type EnvColorEntry struct {
	Op  EnvColorOp
	Arg EnvColor
}

// EnvColorTrack is a timeline track of a colour attribute.
type EnvColorTrack struct {
	Op        EnvColorOp
	Ease      EnvEase
	Keyframes []EnvColorKeyframe
}

// EnvColorKeyframe is a keyframe's tick and modifier argument.
type EnvColorKeyframe struct {
	Ticks int32
	Arg   EnvColor
}

// EnvColorFromARGB unpacks a 32-bit ARGB colour.
func EnvColorFromARGB(c uint32) EnvColor {
	return EnvColor{float32(c>>16&0xff) / 255, float32(c>>8&0xff) / 255, float32(c&0xff) / 255, float32(c>>24) / 255}
}

// EnvColorLerp interpolates every channel like EnvLerp.
func EnvColorLerp(delta float32, from, to EnvColor) EnvColor {
	for i := range from {
		from[i] = EnvLerp(delta, from[i], to[i])
	}
	return from
}

// Apply modifies v by the entry; rgb selects the RGB attribute forms of alpha_blend.
func (e EnvColorEntry) Apply(v EnvColor, rgb bool) EnvColor {
	a := e.Arg
	switch e.Op {
	case EnvColorAlphaBlend:
		if a[3] == 0 {
			return v
		}
		if rgb {
			out := EnvColorLerp(a[3], v, a)
			out[3] = v[3]
			return out
		}
		if a[3] == 1 {
			return a
		}
		alpha := a[3] + float32(v[3]*(1-a[3]))
		for i := range 3 {
			v[i] = (float32(a[i]*a[3]) + float32(v[i]*(alpha-a[3]))) / alpha
		}
		v[3] = alpha
		return v
	case EnvColorAdd:
		for i := range 3 {
			v[i] = min(v[i]+a[i], 1)
		}
		return v
	case EnvColorSubtract:
		for i := range 3 {
			v[i] = max(v[i]-a[i], 0)
		}
		return v
	case EnvColorMultiply:
		for i := range v {
			v[i] *= a[i]
		}
		return v
	case EnvColorBlendToGray:
		grey := float32(v[0]*0.3) + float32(v[1]*0.59)
		grey += float32(v[2] * 0.11)
		grey = min(max(float32(grey*a[0]), 0), 1)
		return EnvColorLerp(a[1], v, EnvColor{grey, grey, grey, v[3]})
	}
	return a
}

// EnvDimensionColor is the dimension type's own entry for a colour attribute.
func EnvDimensionColor(dimensionType, attribute string) (EnvColorEntry, bool) {
	e, ok := envDimensionColors[dimensionType][attribute]
	return e, ok
}

// EnvBiomeColor is the biome's entry for a colour attribute.
func EnvBiomeColor(biome, attribute string) (EnvColorEntry, bool) {
	e, ok := envBiomeColors[biome][attribute]
	return e, ok
}

// Sample is the track's modifier entry at a clock's total ticks, wrapping like EnvFloatTrack.Sample.
func (t EnvColorTrack) Sample(ticks int64, period int32) EnvColorEntry {
	k := t.Keyframes
	if len(k) == 1 {
		return EnvColorEntry{Op: t.Op, Arg: k[0].Arg}
	}
	if period > 0 {
		ticks = ((ticks % int64(period)) + int64(period)) % int64(period)
	}
	from, to, fromTick, toTick := k[len(k)-1], k[0], int64(k[len(k)-1].Ticks), int64(k[0].Ticks+period)
	if period > 0 && ticks < int64(k[0].Ticks) {
		fromTick, toTick = int64(from.Ticks-period), int64(to.Ticks)
	} else {
		for i := range len(k) - 1 {
			if ticks < int64(k[i+1].Ticks) || period <= 0 && i == len(k)-2 {
				from, to, fromTick, toTick = k[i], k[i+1], int64(k[i].Ticks), int64(k[i+1].Ticks)
				break
			}
		}
	}
	switch {
	case ticks <= fromTick:
		return EnvColorEntry{Op: t.Op, Arg: from.Arg}
	case ticks >= toTick:
		return EnvColorEntry{Op: t.Op, Arg: to.Arg}
	}
	alpha := t.Ease.Apply(float32(ticks-fromTick) / float32(toTick-fromTick))
	return EnvColorEntry{Op: t.Op, Arg: EnvColorLerp(alpha, from.Arg, to.Arg)}
}
