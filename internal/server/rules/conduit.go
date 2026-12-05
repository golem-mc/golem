package rules

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/registry"
)

const ConduitRefreshTicks int64 = 40

const ConduitMinFrame = 16

const ConduitHuntFrame = 42

const ConduitEffectDuration = 260

const ConduitHuntRange = 8

const ConduitAttackDamage = 4.0

func IsConduitFrameBlock(state uint16) bool {
	return registry.BlockOf(state).InTag(registry.TagIDConduitEffectBlock)
}

func ConduitFrame(w BlockReader, x, y, z int32) int {
	for dx := int32(-1); dx <= 1; dx++ {
		for dy := int32(-1); dy <= 1; dy++ {
			for dz := int32(-1); dz <= 1; dz++ {
				if !IsWater(w.BlockAt(x+dx, y+dy, z+dz)) {
					return 0
				}
			}
		}
	}
	frame := 0
	for ox := int32(-2); ox <= 2; ox++ {
		for oy := int32(-2); oy <= 2; oy++ {
			for oz := int32(-2); oz <= 2; oz++ {
				ax, ay, az := absCell(ox), absCell(oy), absCell(oz)
				if ax <= 1 && ay <= 1 && az <= 1 {
					continue
				}
				open := (ox != 0 || (ay != 2 && az != 2)) &&
					(oy != 0 || (ax != 2 && az != 2)) &&
					(oz != 0 || (ax != 2 && ay != 2))
				if !open && IsConduitFrameBlock(w.BlockAt(x+ox, y+oy, z+oz)) {
					frame++
				}
			}
		}
	}
	return frame
}

func ConduitHunts(x, y, z int32, minX, minY, minZ, maxX, maxY, maxZ float64) bool {
	return maxX > float64(x)-ConduitHuntRange && minX < float64(x)+1+ConduitHuntRange &&
		maxY > float64(y)-ConduitHuntRange && minY < float64(y)+1+ConduitHuntRange &&
		maxZ > float64(z)-ConduitHuntRange && minZ < float64(z)+1+ConduitHuntRange
}

func ConduitEffectRange(frame int) int {
	return frame / 7 * 16
}

func ConduitPower() effect.Instance {
	return effect.New(effectConduitPower, ConduitEffectDuration, 0, true, true, true)
}

func ConduitReaches(x, y, z int32, px, py, pz float64, reach int) bool {
	dx := float64(x) - math.Floor(px)
	dy := float64(y) - math.Floor(py)
	dz := float64(z) - math.Floor(pz)
	return dx*dx+dy*dy+dz*dz < float64(reach)*float64(reach)
}

func absCell(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func ConduitToggleSound(active bool) registry.Sound {
	if active {
		return registry.SoundBlockConduitActivate
	}
	return registry.SoundBlockConduitDeactivate
}

func ConduitAmbientPulse(age int64) bool {
	return age%80 == 0
}

func ConduitShortAmbient(age, next int64, rng *rand.Rand) (int64, bool) {
	if age <= next {
		return next, false
	}
	return age + 60 + int64(rng.Intn(40)), true
}
