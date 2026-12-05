package world

import "math"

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
