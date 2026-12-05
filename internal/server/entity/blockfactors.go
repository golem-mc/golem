package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type stuckFactor [3]float64

func (s *stuckFactor) scale(dx, dy, dz float64) (float64, float64, float64, bool) {
	if s[0]*s[0]+s[1]*s[1]+s[2]*s[2] <= 1.0e-7 {
		*s = stuckFactor{}
		return dx, dy, dz, false
	}
	f := *s
	*s = stuckFactor{}
	return dx * f[0], dy * f[1], dz * f[2], true
}

func blockSpeedFactor(w World, x, feetY, z float64) float64 {
	return blockSpeedFactorIn(w, feetBlock(w, x, feetY, z), x, feetY, z)
}

func blockSpeedFactorIn(w World, feet uint16, x, feetY, z float64) float64 {
	if here, useHere := speedFactorHere(feet); useHere {
		return here
	}
	return rules.BlockSpeedFactor(blockBelowFeet(w, x, feetY, z))
}

func feetBlock(w World, x, feetY, z float64) uint16 {
	return w.BlockAt(int32(math.Floor(x)), int32(math.Floor(feetY)), int32(math.Floor(z)))
}

func blockSpeedFactorSupported(w World, x, feetY, z float64, sup rules.Support, supState uint16) float64 {
	if here, useHere := speedFactorHere(feetBlock(w, x, feetY, z)); useHere {
		return here
	}
	return rules.BlockSpeedFactor(rules.BelowState(w, feetY, x, z, sup, supState))
}

func speedFactorHere(state uint16) (factor float64, useHere bool) {
	here := rules.BlockSpeedFactor(state)
	return here, here != 1 || registry.BlockOf(state) == registry.BlockWater || registry.BlockOf(state) == registry.BlockBubbleColumn
}

func blockJumpFactor(w World, x, feetY, z float64) float64 {
	here := rules.BlockJumpFactor(feetBlock(w, x, feetY, z))
	if here != 1 {
		return here
	}
	return rules.BlockJumpFactor(blockBelowFeet(w, x, feetY, z))
}

func blockBelowFeet(w World, x, feetY, z float64) uint16 {
	return w.BlockAt(int32(math.Floor(x)), int32(math.Floor(feetY-0.500001)), int32(math.Floor(z)))
}

func stuckIn(w World, box AABB, x, feetY, z float64, mv contactMove, living, weaving, skipWeb, skipBerry bool) stuckFactor {
	var out stuckFactor
	fx, fy, fz := int32(math.Floor(x)), int32(math.Floor(feetY)), int32(math.Floor(z))
	falling := living && world.PowderSnowFalling(mv.fall) != nil &&
		registry.BlockOf(w.BlockAt(fx, fy, fz)) == registry.BlockPowderSnow
	if falling {
		out = mv.fallingSnowStuck(w, box, x, feetY, z)
	}
	box.insideCells(func(cx, cy, cz int32) {
		state := w.BlockAt(cx, cy, cz)
		if living && registry.BlockOf(state) == registry.BlockPowderSnow && (falling || cx != fx || cy != fy || cz != fz) {
			return
		}
		mx, my, mz, ok := rules.StuckMultiplier(state, living, weaving)
		if !ok || skipWeb && registry.BlockOf(state) == registry.BlockCobweb || skipBerry && registry.BlockOf(state) == registry.BlockSweetBerryBush {
			return
		}
		out = stuckFactor{mx, my, mz}
	})
	return out
}

func insideNonLiving(state uint16, sideways bool, stuck *stuckFactor) (flake bool) {
	if mx, my, mz, ok := rules.StuckMultiplier(state, false, false); ok {
		*stuck = stuckFactor{mx, my, mz}
	}
	return sideways && registry.BlockOf(state) == registry.BlockPowderSnow
}

type contactMove struct {
	fall                float64
	fromX, fromY, fromZ float64
}

func (mv contactMove) fallingSnowStuck(w World, box AABB, x, feetY, z float64) (out stuckFactor) {
	dx, dy, dz := x-mv.fromX, feetY-mv.fromY, z-mv.fromZ
	start := box.moved(-dx, -dy, -dz)
	forEachCellBetween(mv.fromX, mv.fromY, mv.fromZ, x, feetY, z, box, func(cx, cy, cz int32, _ int) bool {
		state := w.BlockAt(cx, cy, cz)
		if registry.BlockOf(state) != registry.BlockPowderSnow {
			return true
		}
		fx, fy, fz := float64(cx), float64(cy), float64(cz)
		if start.collidedAlongVector(dx, dy, dz, AABB{fx, fy, fz, fx + 1, fy + world.PowderSnowFalling(mv.fall)[0].MaxY, fz + 1}) {
			mx, my, mz, _ := rules.StuckMultiplier(state, true, false)
			out = stuckFactor{mx, my, mz}
		}
		return true
	})
	return out
}
