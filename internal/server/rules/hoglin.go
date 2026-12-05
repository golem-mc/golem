package rules

import "math"

func HoglinBlowDamage(attack float64, roll int) float64 {
	return attack/2 + float64(roll)
}

func HoglinThrow(knockback, resistance, dx, dz, angle, h, v float64) (vx, vy, vz float64, ok bool) {
	power := knockback - resistance
	if power <= 0 {
		return 0, 0, 0, false
	}
	length := math.Hypot(dx, dz)
	if length < 1e-5 {
		dx, dz, length = 0, 0, 1
	}
	px, pz := dx/length*power*h, dz/length*power*h
	cos, sin := math.Cos(angle), math.Sin(angle)
	return px*cos + pz*sin, power * v, pz*cos - px*sin, true
}
