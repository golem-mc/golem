package entity

import (
	"math"
	"math/rand"
)

const (
	EyeTrackingRange       = 4
	EyeInterval            = 4
	EyeHalfWidth           = 0.125
	EyeHeight              = 0.25
	EyeSpawnHeightFraction = 0.5

	eyeLifeTicks    = 80
	eyeFarDistance  = 12.0
	eyeFarRise      = 8.0
	eyeSpeedLerp    = 0.0025
	eyeVerticalEase = 0.015
	eyeSurviveRolls = 5
)

type EyeTargets interface {
	NearestEyeTarget(x, y, z int32, radius int) (tx, ty, tz int32, ok bool)
}

type EyeOfEnder struct {
	waterEntry

	ID int32
	Place
	VX, VY, VZ float64
	Dead       bool

	targetX, targetY, targetZ float64
	hasTarget                 bool
	life                      int
	survive                   bool
}

func NewEyeOfEnder(id int32, x, y, z float64) *EyeOfEnder {
	return &EyeOfEnder{ID: id, X: x, Y: y, Z: z}
}

func (e *EyeOfEnder) SignalTo(tx, ty, tz float64, rng *rand.Rand) {
	dx, dz := tx-e.X, tz-e.Z
	horizontal := math.Hypot(dx, dz)
	if horizontal > eyeFarDistance {
		e.targetX = e.X + dx/horizontal*eyeFarDistance
		e.targetY = e.Y + eyeFarRise
		e.targetZ = e.Z + dz/horizontal*eyeFarDistance
	} else {
		e.targetX, e.targetY, e.targetZ = tx, ty, tz
	}
	e.hasTarget = true
	e.life = 0
	e.survive = rng.Intn(eyeSurviveRolls) > 0
	e.rng = rng
}

func (e *EyeOfEnder) Survives() bool { return e.survive }

func (e *EyeOfEnder) Step(w World) (ended bool, splash *WaterSplash) {
	if e.Dead {
		return false, nil
	}
	splash = e.step(w, e.Box(), e.VX, e.VY, e.VZ)
	nx, ny, nz := e.X+e.VX, e.Y+e.VY, e.Z+e.VZ
	if e.hasTarget {
		e.VX, e.VY, e.VZ = e.steer(nx, ny, nz)
	}
	e.SetPos(nx, ny, nz)
	e.life++
	if e.life > eyeLifeTicks {
		e.Dead = true
		return true, splash
	}
	return false, splash
}

func (e *EyeOfEnder) steer(px, py, pz float64) (vx, vy, vz float64) {
	hx, hz := e.targetX-px, e.targetZ-pz
	hLen := math.Hypot(hx, hz)
	speed := math.Hypot(e.VX, e.VZ)
	speed += (hLen - speed) * eyeSpeedLerp
	vy = e.VY
	if hLen < 1 {
		speed *= 0.8
		vy *= 0.8
	}
	want := -1.0
	if py-e.VY < e.targetY {
		want = 1.0
	}
	vy += (want - vy) * eyeVerticalEase
	if hLen == 0 {
		return 0, vy, 0
	}
	return hx * speed / hLen, vy, hz * speed / hLen
}

func (e *EyeOfEnder) Box() AABB {
	return AABB{e.X - EyeHalfWidth, e.Y, e.Z - EyeHalfWidth,
		e.X + EyeHalfWidth, e.Y + EyeHeight, e.Z + EyeHalfWidth}
}

func (e *EyeOfEnder) BlastBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	b := e.Box()
	return b.Corners()
}

func (e *EyeOfEnder) EyePosition() (x, y, z float64) {
	return e.X, e.Y + float64(float32(EyeHeight)*0.85), e.Z
}

func (e *EyeOfEnder) Push(vx, vy, vz float64) {
	e.VX += vx
	e.VY += vy
	e.VZ += vz
}
