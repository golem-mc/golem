package rules

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

const (
	smashFallThreshold = 1.5

	smashHeavyThreshold = 5.0

	SmashKnockbackRadius = 3.5

	SmashParticles = 750
)

var smashKnockbackPower = float64(float32(0.7))

var SmashLift = float64(float32(0.7))

var SmashAttackerLift = float64(float32(0.01))

func CanSmashAttack(held protocol.ItemStack, fallDistance float64, gliding bool) bool {
	return isMace(held) && fallDistance > smashFallThreshold && !gliding
}

func isMace(held protocol.ItemStack) bool {
	if held.Empty() {
		return false
	}
	return registry.Item(held.ItemID) == registry.ItemMace
}

func SmashDamageBonus(fallDistance, perBlock float64) float64 {
	var damage float64
	switch {
	case fallDistance <= 3:
		damage = 4 * fallDistance
	case fallDistance <= 8:
		damage = 12 + 2*(fallDistance-3)
	default:
		damage = 22 + fallDistance - 8
	}
	return damage + perBlock*fallDistance
}

func HeavySmash(fallDistance float64) bool {
	return fallDistance > smashHeavyThreshold
}

func SmashKnockback(dx, dy, dz, fallDistance, knockbackResistance float64) (vx, vy, vz float64, ok bool) {
	dist := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if dist > SmashKnockbackRadius {
		return 0, 0, 0, false
	}
	power := (SmashKnockbackRadius - dist) * smashKnockbackPower * (1 - knockbackResistance)
	if HeavySmash(fallDistance) {
		power *= 2
	}
	if power <= 0 {
		return 0, 0, 0, false
	}

	if dist < float64(float32(1.0e-5)) {
		return 0, SmashLift, 0, true
	}
	return dx / dist * power, SmashLift, dz / dist * power, true
}
