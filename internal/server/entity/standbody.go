package entity

import (
	"math"
	"math/rand/v2"

	"github.com/golem-mc/golem/internal/server/rules"
)

type StandBody struct {
	Place
	VX, VY, VZ   float64
	OnGround     bool
	FallDistance float64
	LandedFall   float64
	water, lava  fluidTracker
	stuck        stuckFactor
}

func (s *StandBody) Push(vx, vy, vz float64) {
	s.VX += vx
	s.VY += vy
	s.VZ += vz
}

func (s *StandBody) KnockbackAlong(yaw, power, scale float64) {
	if power *= scale; power <= 0 {
		return
	}
	ux, uz := rules.KnockbackFacing(yaw)
	s.knockbackVelocity(ux, uz, power)
}

func (s *StandBody) knockbackVelocity(ux, uz, power float64) {
	s.VX = s.VX/2 + ux*power
	s.VZ = s.VZ/2 + uz*power
	if s.OnGround {
		s.VY = math.Min(0.4, s.VY/2+power)
	}
}

func (s *StandBody) KnockbackFrom(x, z, power, scale float64) {
	if power *= scale; power <= 0 {
		return
	}
	dx, dz := x-s.X, z-s.Z
	for dx*dx+dz*dz < 1e-5 {
		dx = (rand.Float64() - rand.Float64()) * 0.01
		dz = (rand.Float64() - rand.Float64()) * 0.01
	}
	length := math.Hypot(dx, dz)
	s.knockbackVelocity(-dx/length, -dz/length, power)
}

func (s *StandBody) updateFluids(w World, box AABB, eyeHeight float64) {
	eye := s.Y + eyeHeight
	updateFluid(w, box, s.X, eye, s.Z, true, &s.water, &s.lava)
	if s.water.height > 0 {
		if dx, dy, dz, any := s.water.currentImpulse(waterCurrent, s.VX, s.VZ); any {
			s.VX += dx
			s.VY += dy
			s.VZ += dz
		}
	}
	if s.lava.height > 0 {
		scale := lavaCurrent
		if w.FastLava() {
			scale = fastLavaCurrent
		}
		if dx, dy, dz, any := s.lava.currentImpulse(scale, s.VX, s.VZ); any {
			s.VX += dx
			s.VY += dy
			s.VZ += dz
		}
	}
}

func (s *StandBody) ResetRidingMotion() {
	s.VX, s.VY, s.VZ, s.FallDistance = 0, 0, 0, 0
}

func (s *StandBody) settleVelocity() {
	if math.Abs(s.VX) < 0.003 {
		s.VX = 0
	}
	if math.Abs(s.VY) < 0.003 {
		s.VY = 0
	}
	if math.Abs(s.VZ) < 0.003 {
		s.VZ = 0
	}
}

const (
	collisionTolerance = float64(float32(1e-5))
)

func (s *StandBody) travel(w World, box AABB, halfWidth, baseGravity float64, slowFalling bool, lift float64, levitating bool) (landed float64) {
	s.settleVelocity()
	falling := s.VY <= 0
	gravity := effectiveGravity(baseGravity, falling && slowFalling)

	if s.water.height > 0 || s.lava.height > 0 {
		s.OnGround, landed = s.move(w, box, halfWidth, gravity, false)
		if s.water.height > 0 {
			s.VX *= defaultWaterSlowDown
			s.VZ *= defaultWaterSlowDown
			s.VY = fluidFallVelocity(s.VY*0.8, gravity, falling)
		} else {
			if s.lava.height <= lavaShallowDepth {
				s.VX *= 0.5
				s.VZ *= 0.5
				s.VY = fluidFallVelocity(s.VY*0.8, gravity, falling)
			} else {
				s.VX *= 0.5
				s.VY *= 0.5
				s.VZ *= 0.5
			}
			s.VY -= gravity / 4
		}
	} else {
		onGround := s.OnGround
		if s.FallDistance != 0 || math.Abs(s.VX) > climbSpeed || math.Abs(s.VZ) > climbSpeed || s.VY < -climbSpeed {
			if s.onClimbable(w) {
				clampClimb(&s.VX, &s.VY, &s.VZ, &s.FallDistance)
			}
		}
		s.OnGround, landed = s.move(w, box, halfWidth, gravity, true)
		if levitating {
			s.VY += (lift - s.VY) * 0.2
		} else {
			s.VY -= effectiveGravity(baseGravity, s.VY <= 0 && slowFalling)
		}
		s.VY *= ArmorStandDrag
		g := ArmorStandAirDrag
		if onGround {
			g *= groundFrictionBelow(w, s.X, s.Y, s.Z, halfWidth)
		}
		s.VX *= g
		s.VZ *= g
	}
	if s.OnGround {
		slimeStep(w, s.X, s.Y, s.Z, halfWidth, s.VY, &s.VX, &s.VZ)
	}
	return landed
}

func (s *StandBody) move(w World, box AABB, halfWidth, gravity float64, dry bool) (onGround bool, fall float64) {
	ctx, startY := fallCtx(s.FallDistance), s.Y
	dx, dy, dz, stuck := s.stuck.scale(s.VX, s.VY, s.VZ)
	if stuck {
		s.VX, s.VY, s.VZ = 0, 0, 0
	}
	var ax, az, ay float64
	if dy != 0 {
		box, _, ay = clipAllowed(w, ctx, box, axisY, dy)
	}
	if dx != 0 || dz != 0 {
		_, _, ax, az = collideHorizontalAllowed(w, ctx, box, dx, dz)
	}
	moved := ax*ax + ay*ay + az*az
	if moved != 0 && (moved > 1e-7 || dx*dx+dy*dy+dz*dz-moved < 1e-7) {
		s.SetPos(s.X+ax, s.Y+ay, s.Z+az)
	}
	if ay != dy {
		onGround = dy < 0
		if onGround {
			s.VY = s.bounce(w, halfWidth, ax, az, ay, gravity)
		} else {
			s.VY = 0
		}
	}
	var blockedXZ bool
	if math.Abs(ax-dx) >= collisionTolerance {
		s.VX, blockedXZ = 0, true
	}
	if math.Abs(az-dz) >= collisionTolerance {
		s.VZ, blockedXZ = 0, true
	}
	fx, fy, fz := int32(math.Floor(s.X)), int32(math.Floor(s.Y)), int32(math.Floor(s.Z))
	feet := w.BlockAt(fx, fy, fz)
	if dry && blockedXZ && rules.ClimbableFrom(w, feet, fx, fy, fz) {
		s.VY = climbUp
	}
	f := blockSpeedFactorIn(w, feet, s.X, s.Y, s.Z)
	s.VX *= f
	s.VZ *= f
	return onGround, bankFall(&s.FallDistance, startY, s.Y, onGround)
}

func (s *StandBody) bounce(w World, halfWidth, ax, az, ay, gravity float64) float64 {
	if -s.VY <= gravity {
		return 0
	}
	_, _, _, state, _ := rules.OnPosCellMoved(w, s.X, s.Y, s.Z, halfWidth, ax, az, 0, false)
	return rules.BouncedFall(s.VY, ay, gravity, airDragFloat, rules.BlockBounceRestitution(state, true))
}

func (s *StandBody) onClimbable(w World) bool {
	_, climbs := rules.ClimbableAt(w, int32(math.Floor(s.X)), int32(math.Floor(s.Y)), int32(math.Floor(s.Z)))
	return climbs
}

func effectiveGravity(baseGravity float64, slowFalling bool) float64 {
	if slowFalling {
		return math.Min(baseGravity, 0.01)
	}
	return baseGravity
}

func fluidFallVelocity(vy, gravity float64, falling bool) float64 {
	adjusted := vy - gravity/16
	if gravity != 0 && falling && math.Abs(vy-0.005) >= 0.003 && math.Abs(adjusted) < 0.003 {
		return -0.003
	}
	return adjusted
}
