package terrain

import "math"

func (s *MaterialSystem) band(x, y, z int32) Material {
	return s.bandFromNoise(y, s.clayBandsOffset.Get3D(float64(x), 0, float64(z)))
}

func floatBits(v float32) uint32 { return math.Float32bits(v) }
