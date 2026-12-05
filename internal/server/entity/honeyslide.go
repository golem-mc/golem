package entity

import (
	"github.com/golem-mc/golem/internal/server/rules"

	"github.com/golem-mc/golem/registry"
)

func honeySlideCell(state uint16, x, y, z int32, px, py, pz, width float64, onGround bool, vx, vy, vz, fall *float64) bool {
	if registry.BlockOf(state) != registry.BlockHoneyBlock || !rules.HoneySliding(x, y, z, px, py, pz, *vy, width, onGround) {
		return false
	}
	*vx, *vy, *vz = rules.HoneySlide(*vx, *vy, *vz)
	*fall = 0
	return true
}
