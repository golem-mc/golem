package levelgen

import (
	"math"
	"sync"
)

const OverworldSeaLevel = 63

func PositionSeed(x, y, z int32) int64 {
	seed := int64(x*3129871) ^ int64(z)*116129781 ^ int64(y)
	seed = seed*seed*42317861 + seed*11
	return seed >> 16
}

func floorDiv(a, b int32) int32 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

func MthSin(v float64) float32 {
	return sinTable()[JavaLong(v*10430.378350470453)&0xFFFF]
}

func MthCos(v float64) float32 {
	return sinTable()[JavaLong(v*10430.378350470453+16384)&0xFFFF]
}

var sinTable = sync.OnceValue(func() *[65536]float32 {
	var t [65536]float32
	for i := range t {
		t[i] = float32(math.Sin(float64(i) / 10430.378350470453))
	}
	return &t
})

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
