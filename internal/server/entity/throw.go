package entity

import (
	"math"
	"math/rand"
)

const throwSpeed = 0.3

const ThrowSpawnBelow = 0.3

func lookVector(yaw, pitch float32) (x, y, z float64) {
	radYaw, radPitch := float64(yaw)*math.Pi/180, float64(pitch)*math.Pi/180
	return -math.Sin(radYaw) * math.Cos(radPitch),
		-math.Sin(radPitch),
		math.Cos(radYaw) * math.Cos(radPitch)
}

func LookVector(yaw, pitch float32) (x, y, z float64) {
	return lookVector(yaw, pitch)
}

func ThrowVelocity(yaw, pitch float32, r *rand.Rand) (vx, vy, vz float64) {
	lx, ly, lz := lookVector(yaw, pitch)
	dir := r.Float64() * 2 * math.Pi
	spread := 0.02 * r.Float64()
	return lx*throwSpeed + math.Cos(dir)*spread,
		ly*throwSpeed + 0.1 + (r.Float64()-r.Float64())*0.1,
		lz*throwSpeed + math.Sin(dir)*spread
}

func DropVelocity(r *rand.Rand) (vx, vy, vz float64) {
	speed := r.Float64() * 0.5
	heading := r.Float64() * 2 * math.Pi
	return -math.Sin(heading) * speed, 0.2, math.Cos(heading) * speed
}

func CrossbowShotVector(yaw, pitch, angle float32) (x, y, z float64) {
	vx, vy, vz := lookVector(yaw, pitch)
	if angle == 0 {
		return vx, vy, vz
	}
	ux, uy, uz := lookVector(yaw, pitch-90)
	rad := float64(angle) * math.Pi / 180
	cos, sin := math.Cos(rad), math.Sin(rad)
	return vx*cos + (uy*vz-uz*vy)*sin,
		vy*cos + (uz*vx-ux*vz)*sin,
		vz*cos + (ux*vy-uy*vx)*sin
}
