package world

import "math"

// MthSin reads vanilla's 65536-entry sine table for radians v: scaled to an
// index, wrapped, at the entries' float precision.
// vanilla: Mth.sin, Mth.SIN
func MthSin(v float64) float32 {
	return sinEntry(JavaLong(v*10430.378350470453) & 0xFFFF)
}

// MthCos is MthSin at the table's quarter-turn offset. vanilla: Mth.cos, Mth.SIN
func MthCos(v float64) float32 {
	return sinEntry(JavaLong(v*10430.378350470453+16384) & 0xFFFF)
}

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

func sinEntry(i int64) float32 {
	return float32(math.Sin(float64(i) / 10430.378350470453))
}

var (
	asinTab  [257]float64
	cosTab   [257]float64
	fracBias = math.Float64frombits(4805340802404319232) // vanilla: Mth.FRAC_BIAS
)

func init() {
	for i := range asinTab {
		angle := math.Asin(float64(i) / 256)
		asinTab[i] = angle
		cosTab[i] = math.Cos(angle)
	}
}

// vanilla: Mth.fastInvSqrt
func fastInvSqrt(x float64) float64 {
	half := 0.5 * x
	bits := math.Float64bits(x)
	estimate := math.Float64frombits(6910469410427058090 - (bits >> 1))
	return estimate * (1.5 - half*estimate*estimate)
}

// MthRadToDeg is vanilla's truncated 180/pi; it differs from the float64 quotient in the low bits.
// vanilla: Mth.RAD_TO_DEG
const MthRadToDeg = 57.2957763671875

// MthAtan2 uses vanilla's approximation, whose error is visible in raw rotation values.
// vanilla: Mth.atan2
func MthAtan2(y, x float64) float64 {
	lengthSquared := x*x + y*y
	if math.IsNaN(lengthSquared) {
		return math.NaN()
	}
	negativeY := y < 0
	if negativeY {
		y = -y
	}
	negativeX := x < 0
	if negativeX {
		x = -x
	}
	steep := y > x
	if steep {
		y, x = x, y
	}
	invLength := fastInvSqrt(lengthSquared)
	x *= invLength
	y *= invLength
	// Adding the bias rounds y to a multiple of 1/256 and puts the index in the low bits.
	biasedY := fracBias + y
	index := int32(math.Float64bits(biasedY))
	sin := biasedY - fracBias
	delta := y*cosTab[index] - x*sin
	angle := asinTab[index] + (6+delta*delta)*delta*(1.0/6)
	if steep {
		angle = math.Pi/2 - angle
	}
	if negativeX {
		angle = math.Pi - angle
	}
	if negativeY {
		angle = -angle
	}
	return angle
}
