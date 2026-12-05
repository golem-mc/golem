package rules

import "math"

func DamageStat(damage float64) int32 {
	return int32(math.Floor(damage*10 + 0.5))
}
