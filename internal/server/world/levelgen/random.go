package levelgen

import (
	"crypto/md5"
	"encoding/binary"
	"math"
	"math/bits"
)

type RandomSource interface {
	Fork() RandomSource
	ForkPositional() PositionalRandomFactory
	SetSeed(seed int64)
	NextInt() int32
	NextIntN(bound int32) int32
	NextLong() int64
	NextBoolean() bool
	NextFloat() float32
	NextDouble() float64
	NextGaussian() float64
	ConsumeCount(n int)
}

type PositionalRandomFactory interface {
	At(x, y, z int32) RandomSource
	SeedAt(r RandomSource, x, y, z int32)
	FromHashOf(name string) RandomSource
	FromSeed(seed int64) RandomSource
}

const (
	goldenRatio64 = -7046029254386353131
	silverRatio64 = 7640891576956012809
)

var (
	floatUnit  = float32(5.9604645e-8)
	doubleUnit = float64(float32(1.110223e-16))
)

type Seed128 struct{ Lo, Hi int64 }

func mixStafford13(z int64) int64 {
	u := uint64(z)
	u = (u ^ u>>30) * 0xBF58476D1CE4E5B9
	u = (u ^ u>>27) * 0x94D049BB133111EB
	return int64(u ^ u>>31)
}

func UpgradeSeedTo128bit(seed int64) Seed128 {
	lo := seed ^ 0x6A09E667F3BCC909
	hi := lo + goldenRatio64
	return Seed128{mixStafford13(lo), mixStafford13(hi)}
}

func SeedFromHashOf(name string) Seed128 {
	h := md5.Sum([]byte(name))
	return Seed128{int64(binary.BigEndian.Uint64(h[:8])), int64(binary.BigEndian.Uint64(h[8:]))}
}

type Xoroshiro128PlusPlus struct{ lo, hi uint64 }

func NewXoroshiro128PlusPlus(lo, hi int64) Xoroshiro128PlusPlus {
	if lo|hi == 0 {
		lo, hi = goldenRatio64, silverRatio64
	}
	return Xoroshiro128PlusPlus{uint64(lo), uint64(hi)}
}

func (x *Xoroshiro128PlusPlus) NextLong() int64 {
	s0, s1 := x.lo, x.hi
	result := bits.RotateLeft64(s0+s1, 17) + s0
	s1 ^= s0
	x.lo = bits.RotateLeft64(s0, 49) ^ s1 ^ s1<<21
	x.hi = bits.RotateLeft64(s1, 28)
	return int64(result)
}

type gaussian struct {
	next float64
	have bool
}

func (g *gaussian) nextGaussian(r RandomSource) float64 {
	if g.have {
		g.have = false
		return g.next
	}
	var x, y, rr float64
	for {
		x = float64(2.0*r.NextDouble()) - 1.0
		y = float64(2.0*r.NextDouble()) - 1.0
		rr = float64(x*x) + float64(y*y)
		if rr < 1.0 && rr != 0.0 {
			break
		}
	}
	m := math.Sqrt(-2.0 * math.Log(rr) / rr)
	g.next = y * m
	g.have = true
	return x * m
}

type XoroshiroRandomSource struct {
	gen   Xoroshiro128PlusPlus
	gauss gaussian
}

func NewXoroshiroRandom(seed int64) *XoroshiroRandomSource {
	s := UpgradeSeedTo128bit(seed)
	return NewXoroshiroRandom128(s.Lo, s.Hi)
}

func NewXoroshiroRandom128(lo, hi int64) *XoroshiroRandomSource {
	return &XoroshiroRandomSource{gen: NewXoroshiro128PlusPlus(lo, hi)}
}

func (r *XoroshiroRandomSource) Fork() RandomSource {
	lo := r.gen.NextLong()
	return NewXoroshiroRandom128(lo, r.gen.NextLong())
}

func (r *XoroshiroRandomSource) ForkPositional() PositionalRandomFactory {
	lo := r.gen.NextLong()
	return XoroshiroPositionalRandomFactory{lo, r.gen.NextLong()}
}

func (r *XoroshiroRandomSource) SetSeed(seed int64) {
	s := UpgradeSeedTo128bit(seed)
	r.gen = NewXoroshiro128PlusPlus(s.Lo, s.Hi)
	r.gauss.have = false
}

func (r *XoroshiroRandomSource) NextInt() int32 { return int32(r.gen.NextLong()) }

func (r *XoroshiroRandomSource) NextIntN(bound int32) int32 {
	if bound <= 0 {
		panic("levelgen: bound must be positive")
	}
	b := uint64(uint32(bound))
	m := uint64(uint32(r.NextInt())) * b
	frac := m & 0xFFFFFFFF
	if frac < b {
		threshold := uint64(uint32(-bound) % uint32(bound))
		for frac < threshold {
			m = uint64(uint32(r.NextInt())) * b
			frac = m & 0xFFFFFFFF
		}
	}
	return int32(m >> 32)
}

func (r *XoroshiroRandomSource) NextLong() int64 { return r.gen.NextLong() }

func (r *XoroshiroRandomSource) NextBoolean() bool { return r.gen.NextLong()&1 != 0 }

func (r *XoroshiroRandomSource) NextFloat() float32 {
	return float32(r.nextBits(24)) * floatUnit
}

func (r *XoroshiroRandomSource) NextDouble() float64 {
	return float64(r.nextBits(53)) * doubleUnit
}

func (r *XoroshiroRandomSource) NextGaussian() float64 { return r.gauss.nextGaussian(r) }

func (r *XoroshiroRandomSource) ConsumeCount(n int) {
	for range n {
		r.gen.NextLong()
	}
}

func (r *XoroshiroRandomSource) nextBits(n uint) uint64 {
	return uint64(r.gen.NextLong()) >> (64 - n)
}

type XoroshiroPositionalRandomFactory struct{ Lo, Hi int64 }

func (f XoroshiroPositionalRandomFactory) At(x, y, z int32) RandomSource {
	return NewXoroshiroRandom128(PositionSeed(x, y, z)^f.Lo, f.Hi)
}

func (f XoroshiroPositionalRandomFactory) SeedAt(r RandomSource, x, y, z int32) {
	*r.(*XoroshiroRandomSource) = XoroshiroRandomSource{gen: NewXoroshiro128PlusPlus(PositionSeed(x, y, z)^f.Lo, f.Hi)}
}

func (f XoroshiroPositionalRandomFactory) FromHashOf(name string) RandomSource {
	s := SeedFromHashOf(name)
	return NewXoroshiroRandom128(s.Lo^f.Lo, s.Hi^f.Hi)
}

func (f XoroshiroPositionalRandomFactory) FromSeed(seed int64) RandomSource {
	return NewXoroshiroRandom128(seed^f.Lo, seed^f.Hi)
}
