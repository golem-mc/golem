package levelgen

import (
	"math"
	"sync"
)

// OverworldSeaLevel is the overworld's sea level. vanilla: NoiseGeneratorSettings.seaLevel
const OverworldSeaLevel = 63

// PositionSeed hashes a block position into a seed. x*3129871 wraps as a
// Java int before it widens to long. vanilla: Mth.getSeed
func PositionSeed(x, y, z int32) int64 {
	seed := int64(x*3129871) ^ int64(z)*116129781 ^ int64(y)
	seed = seed*seed*42317861 + seed*11
	return seed >> 16
}

// floorDiv is vanilla: Math.floorDiv.
func floorDiv(a, b int32) int32 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

// MthSin reads vanilla's 65536-entry sine table. vanilla: Mth.sin
func MthSin(v float64) float32 {
	return sinTable()[JavaLong(v*10430.378350470453)&0xFFFF]
}

// MthCos is MthSin a quarter turn on. vanilla: Mth.cos
func MthCos(v float64) float32 {
	return sinTable()[JavaLong(v*10430.378350470453+16384)&0xFFFF]
}

// sinTable is built on first use; 256 KiB is too much for every importer's
// start-up.
var sinTable = sync.OnceValue(func() *[65536]float32 {
	var t [65536]float32
	for i := range t {
		t[i] = float32(math.Sin(float64(i) / 10430.378350470453))
	}
	return &t
})

// JavaLong converts a double to a long like Java's cast: NaN to 0, out-of-range
// values pinned to the nearest end, where Go's conversion is
// implementation-defined.
// vanilla: JLS 5.1.3
func JavaLong(v float64) int64 {
	switch {
	case math.IsNaN(v):
		return 0
	case v >= 9223372036854775808.0:
		return math.MaxInt64
	case v <= -9223372036854775808.0:
		return math.MinInt64
	}
	return int64(v)
}
