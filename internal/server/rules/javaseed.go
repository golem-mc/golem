package rules

type JavaRandom struct {
	seed int64
}

const (
	javaRandomMultiplier = 0x5DEECE66D
	javaRandomIncrement  = 11
	javaRandomMask       = 1<<48 - 1
)

func NewJavaRandom(seed int64) *JavaRandom {
	r := &JavaRandom{}
	r.SetSeed(seed)
	return r
}

func (r *JavaRandom) SetSeed(seed int64) {
	r.seed = (seed ^ javaRandomMultiplier) & javaRandomMask
}

func (r *JavaRandom) next(bits uint) int32 {
	r.seed = (r.seed*javaRandomMultiplier + javaRandomIncrement) & javaRandomMask
	return int32(r.seed >> (48 - bits))
}

func (r *JavaRandom) NextInt() int32 { return r.next(32) }

func (r *JavaRandom) NextIntBound(bound int32) int32 {
	if bound <= 0 {

		panic("rules: JavaRandom.NextIntBound with a non-positive bound")
	}
	m := bound - 1
	if bound&m == 0 {

		return int32((int64(bound) * int64(r.next(31))) >> 31)
	}
	u := r.next(31)
	v := u % bound
	for u-v+m < 0 {
		u = r.next(31)
		v = u % bound
	}
	return v
}

func (r *JavaRandom) NextFloat() float32 {
	return float32(r.next(24)) / 0x1p24
}

func (r *JavaRandom) NextDouble() float64 {
	return float64((int64(r.next(26))<<27)+int64(r.next(27))) * (1.0 / (1 << 53))
}

func (r *JavaRandom) Triangle(mean, spread float64) float64 {
	return mean + spread*(r.NextDouble()-r.NextDouble())
}

func (r *JavaRandom) TriangleFloat(mean, spread float32) float32 {
	return mean + spread*(r.NextFloat()-r.NextFloat())
}

type LootRand interface {
	Intn(n int) int
	Int31n(n int32) int32
	Float32() float32
}

func SeededLootRandom(seed int64) LootRand {
	if seed == 0 {
		return nil
	}
	return NewJavaRandom(seed)
}

func (r *JavaRandom) Intn(n int) int { return int(r.NextIntBound(int32(n))) }

func (r *JavaRandom) Int31n(n int32) int32 { return r.NextIntBound(n) }

func (r *JavaRandom) NextBoolean() bool { return r.next(1) != 0 }

func nextBoolean(rng LootRand) bool {
	if bits, ok := rng.(interface{ NextBoolean() bool }); ok {
		return bits.NextBoolean()
	}
	return rng.Intn(2) != 0
}

type lootEnchantRand struct{ LootRand }

func (r lootEnchantRand) NextIntBound(bound int32) int32 { return r.Int31n(bound) }
func (r lootEnchantRand) NextFloat() float32             { return r.Float32() }

func (r *JavaRandom) Float32() float32 { return r.NextFloat() }
