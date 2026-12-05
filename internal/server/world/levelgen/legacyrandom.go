package levelgen

import "unicode/utf16"

type LegacyRandomSource struct {
	seed  int64
	gauss gaussian
}

func NewLegacyRandom(seed int64) *LegacyRandomSource {
	r := &LegacyRandomSource{}
	r.SetSeed(seed)
	return r
}

func (r *LegacyRandomSource) SetSeed(seed int64) {
	r.seed = (seed ^ 0x5DEECE66D) & 0xFFFFFFFFFFFF
	r.gauss.have = false
}

func (r *LegacyRandomSource) SetDecorationSeed(seed int64, blockX, blockZ int32) int64 {
	r.SetSeed(seed)
	xScale := r.NextLong() | 1
	zScale := r.NextLong() | 1
	result := int64(blockX)*xScale + int64(blockZ)*zScale ^ seed
	r.SetSeed(result)
	return result
}

func (r *LegacyRandomSource) Next(n uint) int32 {
	r.seed = (r.seed*25214903917 + 11) & 0xFFFFFFFFFFFF
	return int32(r.seed >> (48 - n))
}

func (r *LegacyRandomSource) Fork() RandomSource { return NewLegacyRandom(r.NextLong()) }

func (r *LegacyRandomSource) ForkPositional() PositionalRandomFactory {
	return LegacyPositionalRandomFactory{r.NextLong()}
}

func (r *LegacyRandomSource) NextInt() int32 { return r.Next(32) }

func (r *LegacyRandomSource) NextIntN(bound int32) int32 {
	if bound <= 0 {
		panic("levelgen: bound must be positive")
	}
	if bound&(bound-1) == 0 {
		return int32(int64(bound) * int64(r.Next(31)) >> 31)
	}
	for {
		sample := r.Next(31)
		modulo := sample % bound
		if sample-modulo+(bound-1) >= 0 {
			return modulo
		}
	}
}

func (r *LegacyRandomSource) NextLong() int64 {
	upper := int64(r.Next(32))
	return upper<<32 + int64(r.Next(32))
}

func (r *LegacyRandomSource) NextBoolean() bool { return r.Next(1) != 0 }

func (r *LegacyRandomSource) NextFloat() float32 { return float32(r.Next(24)) * floatUnit }

func (r *LegacyRandomSource) NextDouble() float64 {
	upper := int64(r.Next(26))
	return float64(upper<<27+int64(r.Next(27))) * doubleUnit
}

func (r *LegacyRandomSource) NextGaussian() float64 { return r.gauss.nextGaussian(r) }

func (r *LegacyRandomSource) ConsumeCount(n int) {
	for range n {
		r.Next(32)
	}
}

func (r *LegacyRandomSource) SetLargeFeatureSeed(seed int64, chunkX, chunkZ int32) {
	r.SetSeed(seed)
	xScale := r.NextLong()
	zScale := r.NextLong()
	r.SetSeed(int64(chunkX)*xScale ^ int64(chunkZ)*zScale ^ seed)
}

type LegacyPositionalRandomFactory struct{ Seed int64 }

func (f LegacyPositionalRandomFactory) At(x, y, z int32) RandomSource {
	return NewLegacyRandom(PositionSeed(x, y, z) ^ f.Seed)
}

func (f LegacyPositionalRandomFactory) SeedAt(r RandomSource, x, y, z int32) {
	r.(*LegacyRandomSource).SetSeed(PositionSeed(x, y, z) ^ f.Seed)
}

func (f LegacyPositionalRandomFactory) FromHashOf(name string) RandomSource {
	return NewLegacyRandom(int64(javaStringHash(name)) ^ f.Seed)
}

func (f LegacyPositionalRandomFactory) FromSeed(seed int64) RandomSource {
	return NewLegacyRandom(seed)
}

func javaStringHash(s string) int32 {
	var h int32
	for _, c := range utf16.Encode([]rune(s)) {
		h = 31*h + int32(c)
	}
	return h
}
