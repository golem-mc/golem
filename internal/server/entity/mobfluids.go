package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func (m *Mob) mobBox() AABB {
	if m.Type == TypeShulker {
		return m.shulkerBox()
	}
	hw := m.BbWidth() / 2
	return AABB{
		minX: m.X - hw, minY: m.Y, minZ: m.Z - hw,
		maxX: m.X + hw, maxY: m.Y + m.BbHeight(), maxZ: m.Z + hw,
	}
}

func (m *Mob) InWater() bool { return m.waterFluid.height > 0 }

func (m *Mob) InLava() bool { return m.lavaFluid.height > 0 }

func (m *Mob) updateMobFluids(w World) {
	updateFluid(w, m.mobBox(), m.X, m.Y+m.EyeHeight(), m.Z, true, &m.waterFluid, &m.lavaFluid)
	pushed := !m.kind().water && m.Type != TypeTurtle && m.Type != TypeAxolotl && !IsNautilus(m.Type) && m.Type != TypeFrog && (m.Type != TypeDrowned || !m.Swimming)
	if m.waterFluid.height > 0 {
		m.FallDistance = 0
		if pushed {
			if dx, dy, dz, any := m.waterFluid.currentImpulse(waterCurrent, m.VX, m.VZ); any {
				m.VX += dx
				m.VY += dy
				m.VZ += dz
			}
		}
	}
	if pushed && m.lavaFluid.height > 0 {
		scale := lavaCurrent
		if w.FastLava() {
			scale = fastLavaCurrent
		}
		if dx, dy, dz, any := m.lavaFluid.currentImpulse(scale, m.VX, m.VZ); any {
			m.VX += dx
			m.VY += dy
			m.VZ += dz
		}
	}
}

func (m *Mob) fluidJumpThreshold() float64 {
	if m.Type == TypeSulfurCube {
		return m.BbHeight() * 0.2
	}
	eyeHeight := m.EyeHeight()
	if m.Type == TypeBreeze {
		return eyeHeight
	}
	if eyeHeight < 0.4 {
		return 0
	}
	return 0.4
}

func (m *Mob) jumpInLiquid(fluid fluidKind) {
	if m.Type == TypeMagmaCube && fluid == fluidLava {
		m.VY = float64(0.22 + float32(m.Size)*0.05)
		m.Impulse = true
		return
	}
	if m.canFloat {
		m.VY += 0.04
	} else {
		m.VY += 0.3
	}
}

func (m *Mob) jumpFromGround(factor float64) {
	if m.Type == TypeRabbit {
		m.rabbitJump(factor)
		return
	}
	jumpPower := float64(float32(m.attrOr(registry.AttributeJumpStrength, 0.42))*float32(factor) + float32(rules.JumpBoostPower(m.effects.All())))
	if m.isCube() {
		m.VY = jumpPower + m.cubeJumpBonus()
		m.Impulse = true
		return
	}
	if jumpPower <= 1e-5 {
		return
	}
	if jumpPower > m.VY {
		m.VY = jumpPower
	}
}

func (m *Mob) travelInFluid(w World, scan *contactScan) {
	isFalling := m.VY <= 0
	oldY := m.Y
	if m.InWater() && m.Swimming {
		m.drownedSwimTravel(w, scan)
	} else if m.InWater() {
		m.travelInWater(w, scan, m.effectiveGravity(), isFalling, oldY)
	} else {
		m.travelInLava(w, scan, m.effectiveGravity(), isFalling, oldY)
	}
	if m.Type == TypeSulfurCube {
		m.sulfurFloat()
	}
}

func (m *Mob) waterSlowDown() float64 {
	switch m.Type {
	case TypePolarBear:
		return 0.98
	case TypeSkeletonHorse:
		return 0.96
	default:
		return defaultWaterSlowDown
	}
}

func (m *Mob) travelInWater(w World, scan *contactScan, gravity float64, isFalling bool, oldY float64) {
	if m.Type == TypeDolphin {
		m.smoothSwimTravel(w, scan, m.dolphin.speed, m.dolphin.up)
		if m.TargetID == 0 {
			m.VY -= 0.005
		}
		return
	}
	if IsNautilus(m.Type) {
		m.nautilusTravel(w, scan)
		return
	}
	if m.Type == TypeTadpole {
		m.smoothSwimTravel(w, scan, 0.01, m.tadpole.up)
		m.VY -= 0.005
		return
	}
	if m.Type == TypeAxolotl {
		m.axolotlTravelInWater(w, scan)
		return
	}
	if m.Type == TypeTurtle {
		m.turtleTravelInWater(w, scan)
		return
	}
	if m.Type == TypeFrog {
		m.smoothSwimTravel(w, scan, m.frog.speed, m.frog.up)
		return
	}
	slowDown := float32(m.waterSlowDown())
	speed := float32(waterSpeed)
	var walker float32
	if m.attrs != nil {
		walker = float32(m.attrs.Value(registry.AttributeWaterMovementEfficiency))
	}
	if !m.OnGround {
		walker *= 0.5
	}
	if walker > 0 {
		slowDown += (0.54600006 - slowDown) * walker
		speed += (float32(m.walk.speed) - speed) * walker
	}
	if m.hasEffect(registry.MobEffectDolphinsGrace) {
		slowDown = 0.96
	}
	if m.walk.speed > 0 {
		input := math.Min(1, m.walk.speed*0.98)
		m.VX += m.walk.dirX * float64(speed) * input
		m.VZ += m.walk.dirZ * float64(speed) * input
	}
	m.move(w, scan, m.VX, m.VY, m.VZ)
	if m.horizontalCollision && m.onClimbable(w) {
		m.VY = 0.2
	}
	m.VX *= float64(slowDown)
	m.VY = fluidFallVelocity(m.VY*float64(float32(0.8)), gravity, isFalling)
	m.VZ *= float64(slowDown)
	m.jumpOutOfFluid(w, oldY)
}

func (m *Mob) travelInLava(w World, scan *contactScan, gravity float64, isFalling bool, oldY float64) {
	if m.walk.speed > 0 {
		input := math.Min(1, m.walk.speed*0.98)
		m.VX += m.walk.dirX * waterSpeed * input
		m.VZ += m.walk.dirZ * waterSpeed * input
	}
	m.move(w, scan, m.VX, m.VY, m.VZ)
	if m.lavaFluid.height <= m.fluidJumpThreshold() {
		m.VX *= 0.5
		m.VY = fluidFallVelocity(m.VY*float64(float32(0.8)), gravity, isFalling)
		m.VZ *= 0.5
	} else {
		m.VX *= 0.5
		m.VY *= 0.5
		m.VZ *= 0.5
	}
	if gravity != 0 {
		m.VY -= gravity / 4
	}
	m.jumpOutOfFluid(w, oldY)
}

func (m *Mob) jumpOutOfFluid(w World, oldY float64) {
	if !m.horizontalCollision {
		return
	}
	rise := m.VY + 0.6 - m.Y + oldY
	x, z, hw := m.X+m.VX, m.Z+m.VZ, m.BbWidth()/2
	if !boxFits(w, m.collideCtx(), x, z, m.Y+rise, m.BbHeight(), hw) {
		return
	}
	liquid := false
	AABB{x - hw, m.Y + rise, z - hw, x + hw, m.Y + rise + m.BbHeight(), z + hw}.insideCells(func(cx, cy, cz int32) {
		liquid = liquid || world.HoldsFluid(w.BlockAt(cx, cy, cz))
	})
	if !liquid {
		m.VY = 0.3
	}
}
