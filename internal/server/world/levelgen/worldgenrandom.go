package levelgen

type WorldgenRandom struct {
	source *XoroshiroRandomSource
	gauss  gaussian
}

func NewWorldgenRandom(seed int64) *WorldgenRandom {
	return &WorldgenRandom{source: NewXoroshiroRandom(seed)}
}

func (r *WorldgenRandom) next(bits uint) int32 {
	return int32(uint64(r.source.NextLong()) >> (64 - bits))
}

func (r *WorldgenRandom) SetDecorationSeed(seed int64, blockX, blockZ int32) int64 {
	r.SetSeed(seed)
	xScale := r.NextLong() | 1
	zScale := r.NextLong() | 1
	result := int64(blockX)*xScale + int64(blockZ)*zScale ^ seed
	r.SetSeed(result)
	return result
}

func (r *WorldgenRandom) SetFeatureSeed(decorationSeed int64, index, step int32) {
	r.SetSeed(decorationSeed + int64(index) + int64(10000*step))
}

func (r *WorldgenRandom) Fork() RandomSource { return r.source.Fork() }

func (r *WorldgenRandom) ForkPositional() PositionalRandomFactory { return r.source.ForkPositional() }

// SetSeed keeps the cached gaussian: vanilla WorldgenRandom.setSeed does not call super.
func (r *WorldgenRandom) SetSeed(seed int64) {
	r.source.SetSeed(seed)
}

func (r *WorldgenRandom) NextInt() int32 { return r.next(32) }

func (r *WorldgenRandom) NextIntN(bound int32) int32 {
	if bound <= 0 {
		panic("levelgen: bound must be positive")
	}
	if bound&(bound-1) == 0 {
		return int32(int64(bound) * int64(r.next(31)) >> 31)
	}
	for {
		sample := r.next(31)
		modulo := sample % bound
		if sample-modulo+(bound-1) >= 0 {
			return modulo
		}
	}
}

func (r *WorldgenRandom) NextLong() int64 {
	upper := int64(r.next(32))
	return upper<<32 + int64(r.next(32))
}

func (r *WorldgenRandom) NextBoolean() bool { return r.next(1) != 0 }

func (r *WorldgenRandom) NextFloat() float32 { return float32(r.next(24)) * floatUnit }

func (r *WorldgenRandom) NextDouble() float64 {
	upper := int64(r.next(26))
	return float64(upper<<27+int64(r.next(27))) * doubleUnit
}

func (r *WorldgenRandom) NextGaussian() float64 { return r.gauss.nextGaussian(r) }

func (r *WorldgenRandom) ConsumeCount(n int) {
	for range n {
		r.next(32)
	}
}
