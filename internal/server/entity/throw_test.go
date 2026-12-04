package entity

import (
	"math"
	"math/rand"
	"testing"
)

func TestTheLookVectorOfAFewYawAndPitchValues(t *testing.T) {
	tests := []struct {
		yaw, pitch float32
		x, y, z    float64
	}{
		{0, 0, 0, 0, 1},
		{90, 0, -1, 0, 0},
		{180, 0, 0, 0, -1},
		{-90, 0, 1, 0, 0},
		{0, -90, 0, 1, 0},
		{0, 90, 0, -1, 0},
		{45, -30, -math.Sqrt(6) / 4, 0.5, math.Sqrt(6) / 4},
	}
	for _, test := range tests {
		x, y, z := lookVector(test.yaw, test.pitch)
		if !closeEnough(x, test.x) || !closeEnough(y, test.y) || !closeEnough(z, test.z) {
			t.Errorf("lookVector(%v, %v) = (%v, %v, %v), want (%v, %v, %v)",
				test.yaw, test.pitch, x, y, z, test.x, test.y, test.z)
		}
		if length := math.Sqrt(x*x + y*y + z*z); !closeEnough(length, 1) {
			t.Errorf("lookVector(%v, %v) has length %v, want a unit vector",
				test.yaw, test.pitch, length)
		}
	}
}

func TestThrowVelocityIsTheVanillaDrop(t *testing.T) {
	tests := []struct {
		name       string
		yaw, pitch float32
	}{
		{"south and level", 0, 0},
		{"west and level", 90, 0},
		{"straight up", 0, -90},
		{"straight down", 180, 90},
	}
	for _, test := range tests {
		r := rand.New(rand.NewSource(1))
		dir := r.Float64() * 2 * math.Pi
		size := 0.02 * r.Float64()
		rise := (r.Float64() - r.Float64()) * 0.1
		radYaw, radPitch := float64(test.yaw)*math.Pi/180, float64(test.pitch)*math.Pi/180
		sinPitch, cosPitch := math.Sincos(radPitch)
		sinYaw, cosYaw := math.Sincos(radYaw)
		wantX := -sinYaw*cosPitch*0.3 + math.Cos(dir)*size
		wantY := -sinPitch*0.3 + 0.1 + rise
		wantZ := cosYaw*cosPitch*0.3 + math.Sin(dir)*size

		vx, vy, vz := ThrowVelocity(test.yaw, test.pitch, rand.New(rand.NewSource(1)))
		if !closeEnough(vx, wantX) || !closeEnough(vy, wantY) || !closeEnough(vz, wantZ) {
			t.Errorf("%s: ThrowVelocity = (%v, %v, %v), want (%v, %v, %v)",
				test.name, vx, vy, vz, wantX, wantY, wantZ)
		}
	}
}
