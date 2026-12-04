package entity

import (
	"math"
	"math/rand/v2"

	"github.com/golem-mc/golem/internal/server/rules"
)

// StandBody is the shared LivingEntity travel state of armor stands and mannequins.
type StandBody struct {
	Place
	VX, VY, VZ   float64
	OnGround     bool
	FallDistance float64
	// LandedFall is the fall a landing this tick ended, 0 when none.
	LandedFall  float64
	water, lava fluidTracker
	stuck       stuckFactor
	blockedXZ   bool
}

// Push is Entity.push for an explosion's knockback; the body's tick sends
// it.
// vanilla: Entity.push
func (s *StandBody) Push(vx, vy, vz float64) {
	s.VX += vx
	s.VY += vy
	s.VZ += vz
}

// KnockbackAlong is LivingEntity.knockback along the attacker's yaw: halve
// the old velocity, add the push along the facing, and lift a grounded
// body, capped at 0.4. scale is rules.KnockbackScale of the body's attributes.
// vanilla: LivingEntity.knockback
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

// KnockbackFrom shoves the body away from a source position.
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

// updateFluids reads the fluids the stand's box stands in and takes the
// current's push onto the velocity, at the water's strength and the lava's.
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

// ResetRidingMotion clears independent motion and falling while seated.
// vanilla: Entity.rideTick, LivingEntity.rideTick
func (s *StandBody) ResetRidingMotion() {
	s.VX, s.VY, s.VZ, s.FallDistance = 0, 0, 0, 0
}

func (s *StandBody) settleVelocity() {
	// A velocity component under 0.003 is zeroed before the walk, so a slow
	// stand settles instead of creeping.
	// vanilla: LivingEntity.aiStep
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

// travel moves before applying gravity and drag, returning the landed fall distance.
// vanilla: LivingEntity.travelInAir, travelInWater, travelInLava
func (s *StandBody) travel(w World, box AABB, halfWidth, baseGravity float64, slowFalling bool, lift float64, levitating bool) (landed float64) {
	s.settleVelocity()
	falling := s.VY <= 0
	gravity := effectiveGravity(baseGravity, falling && slowFalling)

	if s.water.height > 0 || s.lava.height > 0 {
		s.OnGround, landed = s.move(w, box, halfWidth, gravity)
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
		_, climbing := climbableAt(w, s.X, s.Y, s.Z)
		if climbing {
			clampClimb(&s.VX, &s.VY, &s.VZ, &s.FallDistance)
		}
		s.OnGround, landed = s.move(w, box, halfWidth, gravity)
		if climbing && s.blockedXZ {
			s.VY = climbUp
		}
		if levitating {
			s.VY += (lift - s.VY) * 0.2
		} else {
			// A ceiling hit or bounce can change whether Slow Falling applies.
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
	// stepOn follows the whole travel, drag included.
	// vanilla: LivingEntity.aiStep's applyEffectsFromBlocks
	if s.OnGround {
		slimeStep(w, s.X, s.Y, s.Z, halfWidth, s.VY, &s.VX, &s.VZ)
	}
	return landed
}

// move moves the stand along its velocity as far as blocks allow, axis by
// axis in vanilla's Y, X, Z order, zeroing stopped axes. It reports whether
// it ended on the ground: only a downward collision sets it, so a body
// with no vertical velocity is off the ground.
// vanilla: Entity.move, Entity.setOnGroundWithMovement
func (s *StandBody) move(w World, box AABB, halfWidth, gravity float64) (bool, float64) {
	var onGround bool
	s.blockedXZ = false
	ctx, startY := fallCtx(s.FallDistance), s.Y
	dx, dy, dz, stuck := s.stuck.scale(s.VX, s.VY, s.VZ)
	if stuck {
		s.VX, s.VY, s.VZ = 0, 0, 0
	}
	for _, axis := range [...]int{axisY, axisX, axisZ} {
		d := dy
		switch axis {
		case axisX:
			d = dx
		case axisZ:
			d = dz
		}
		if d == 0 {
			continue
		}
		var blocked bool
		box, _, blocked = clipMove(w, ctx, box, axis, d)
		cx, cz := box.centerXZ()
		s.SetPos(cx, box.minY, cz)
		if !blocked {
			if axis == axisY {
				onGround = false
			}
			continue
		}
		switch axis {
		case axisY:
			onGround = d < 0
			if onGround {
				s.VY = bounceOffGround(w, s.X, s.Y, s.Z, halfWidth, s.VY, s.Y-startY, gravity, airDragFloat, true)
			} else {
				s.VY = 0
			}
		case axisX:
			s.VX, s.blockedXZ = 0, true
		case axisZ:
			s.VZ, s.blockedXZ = 0, true
		}
	}
	f := blockSpeedFactor(w, s.X, s.Y, s.Z)
	s.VX *= f
	s.VZ *= f
	return onGround, bankFall(&s.FallDistance, startY, s.Y, onGround)
}

// vanilla: LivingEntity.getEffectiveGravity
func effectiveGravity(baseGravity float64, slowFalling bool) float64 {
	if slowFalling {
		return math.Min(baseGravity, 0.01)
	}
	return baseGravity
}

// Keep a near-stationary fall from settling at the next tick's movement threshold.
// vanilla: LivingEntity.getFluidFallingAdjustedMovement
func fluidFallVelocity(vy, gravity float64, falling bool) float64 {
	adjusted := vy - gravity/16
	if gravity != 0 && falling && math.Abs(vy-0.005) >= 0.003 && math.Abs(adjusted) < 0.003 {
		return -0.003
	}
	return adjusted
}
