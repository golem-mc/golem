package entity

import (
	"math/rand"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func deflectsProjectile(target *ArrowTarget, windCharge bool) bool {
	if windCharge && target.Type == protocol.EntityTypeBreeze {
		return false
	}
	return registry.EntityType(target.Type).InTag(registry.EntityTypeTagIDDeflectsProjectiles)
}

func reverseDeflection(vx, vy, vz *float64, yaw *float32, r *rand.Rand, power float64) {
	*yaw += 170 + r.Float32()*20
	*vx *= -power * 0.5
	*vy *= -power * 0.5
	*vz *= -power * 0.5
}
