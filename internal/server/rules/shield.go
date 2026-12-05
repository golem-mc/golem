package rules

import (
	"math"

	"github.com/golem-mc/golem/registry"
)

const ShieldBlockDelayTicks int32 = 5

func BlockDelayTicks(b *registry.BlocksAttacks) int32 {
	return int32(math.Floor(float64(b.BlockDelaySeconds)*20 + 0.5))
}

func BlockEngages(b *registry.BlocksAttacks, raisedTicks int32, damageType registry.DamageType) bool {
	return raisedTicks >= BlockDelayTicks(b) &&
		(b.BypassedBy == nil || !b.BypassedBy.Contains(damageType))
}

func BlockAngle(yaw, vx, vz, sx, sz float64) float64 {
	ux, uz := KnockbackFacing(yaw)
	dx, dz := sx-vx, sz-vz
	if n := math.Sqrt(dx*dx + dz*dz); n >= 1e-5 {
		dx, dz = dx/n, dz/n
	} else {
		dx, dz = 0, 0
	}
	return math.Acos(ux*dx + uz*dz)
}

const BlockNoSourceAngle = math.Pi

func ResolveBlockedDamage(b *registry.BlocksAttacks, damageType registry.DamageType, angle, damage float64) float64 {
	var blocked float64
	for _, r := range b.Reductions {
		if angle > float64(float32(math.Pi)/180*r.Angle) {
			continue
		}
		if r.Type != nil && !r.Type.Contains(damageType) {
			continue
		}
		blocked += math.Min(math.Max(float64(r.Base)+float64(r.Factor)*damage, 0), damage)
	}
	return math.Min(math.Max(blocked, 0), damage)
}

func BlockItemDamage(b *registry.BlocksAttacks, blocked float64) int32 {
	f := b.ItemDamage
	if blocked < float64(f.Threshold) {
		return 0
	}
	return int32(math.Floor(float64(f.Base) + float64(f.Factor)*blocked))
}

func BlockDisableTicks(b *registry.BlocksAttacks, baseSeconds float32) int32 {
	seconds := baseSeconds * b.DisableCooldownScale
	if seconds > 0 {
		return int32(math.Floor(float64(seconds*20) + 0.5))
	}
	return 0
}
