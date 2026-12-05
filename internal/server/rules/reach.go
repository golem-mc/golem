package rules

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

const (
	BlockInteractionBuffer  = 1.0
	EntityInteractionBuffer = 3.0
)

func DistToBox(px, py, pz, minX, minY, minZ, maxX, maxY, maxZ float64) float64 {
	dx := max(minX-px, px-maxX, 0)
	dy := max(minY-py, py-maxY, 0)
	dz := max(minZ-pz, pz-maxZ, 0)
	return math.Sqrt(dx*dx + dy*dy + dz*dz)
}

func WithinBlockInteractionRange(rng, ex, ey, ez, bx, by, bz float64) bool {
	return DistToBox(ex, ey, ez, bx, by, bz, bx+1, by+1, bz+1) < rng+BlockInteractionBuffer
}

func WithinEntityInteractionRange(rng, ex, ey, ez, minX, minY, minZ, maxX, maxY, maxZ float64) bool {
	return DistToBox(ex, ey, ez, minX, minY, minZ, maxX, maxY, maxZ) < rng+EntityInteractionBuffer
}

func WithinEntityInteractionRangeBuffered(rng, buffer, ex, ey, ez, minX, minY, minZ, maxX, maxY, maxZ float64) bool {
	return DistToBox(ex, ey, ez, minX, minY, minZ, maxX, maxY, maxZ) < rng+buffer
}

func WithinAttackRange(held protocol.ItemStack, creative bool, rng, ex, ey, ez, minX, minY, minZ, maxX, maxY, maxZ float64) bool {
	minReach, maxReach, margin := AttackReach(held, creative, rng)

	lo := float64(float32(minReach)-float32(margin)) - EntityInteractionBuffer
	hi := float64(float32(maxReach)+float32(margin)) + EntityInteractionBuffer
	d := DistToBox(ex, ey, ez, minX, minY, minZ, maxX, maxY, maxZ)
	return d >= lo && d <= hi
}

const ContainerRangeExtra = 4.0

func WithinContainerRange(rng, ex, ey, ez, bx, by, bz float64) bool {
	return DistToBox(ex, ey, ez, bx, by, bz, bx+1, by+1, bz+1) < rng+ContainerRangeExtra
}

func AttackReach(held protocol.ItemStack, creative bool, rng float64) (minReach, maxReach, margin float64) {
	r := AttackRangeWith(held, rng)
	if creative {
		return float64(r.MinCreativeReach), float64(r.MaxCreativeReach), float64(r.HitboxMargin)
	}
	return float64(r.MinReach), float64(r.MaxReach), float64(r.HitboxMargin)
}

func AttackRangeWith(held protocol.ItemStack, entityRange float64) registry.AttackRange {
	if r, ok := StackAttackRange(held); ok {
		return r
	}
	f := float32(entityRange)
	return registry.AttackRange{MaxReach: f, MaxCreativeReach: f, MobFactor: 1}
}

func StackAttackRange(held protocol.ItemStack) (registry.AttackRange, bool) {
	if held.Empty() {
		return registry.AttackRange{}, false
	}
	if len(held.Raw) > 0 {
		if own, ok := held.AttackRangeOf(); ok {
			return registry.AttackRange(own), true
		}
	}
	if held.Removes(protocol.DataComponentAttackRange) {
		return registry.AttackRange{}, false
	}
	return registry.AttackRangeOf(held.ItemID)
}
