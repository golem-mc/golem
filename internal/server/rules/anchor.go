package rules

import (
	"github.com/golem-mc/golem/registry"
)

var anchorStandUpOffsets = [][3]int32{
	{0, 0, -1}, {-1, 0, 0}, {0, 0, 1}, {1, 0, 0},
	{-1, 0, -1}, {1, 0, -1}, {-1, 0, 1}, {1, 0, 1},
	{0, -1, -1}, {-1, -1, 0}, {0, -1, 1}, {1, -1, 0},
	{-1, -1, -1}, {1, -1, -1}, {-1, -1, 1}, {1, -1, 1},
	{0, 1, -1}, {-1, 1, 0}, {0, 1, 1}, {1, 1, 0},
	{-1, 1, -1}, {1, 1, -1}, {-1, 1, 1}, {1, 1, 1},
	{0, 1, 0},
}

func AnchorStandUpSpot(w BedWorld, x, y, z int32) (px, py, pz float64, ok bool) {
	for _, checkDangerous := range [2]bool{true, false} {
		for _, o := range anchorStandUpOffsets {
			if px, py, pz, ok := safeStandUp(w, x+o[0], y+o[1], z+o[2], checkDangerous); ok {
				return px, py, pz, true
			}
		}
	}
	return 0, 0, 0, false
}

const AnchorMaxCharges = 4

func AnchorState(state uint16) (charges int, ok bool) {
	if registry.BlockOf(state) != registry.BlockRespawnAnchor {
		return 0, false
	}
	charges, _ = registry.StateInt(state, registry.PropCharges)
	return charges, true
}

func AnchorWithCharges(state uint16, charges int) (uint16, bool) {
	return registry.WithInt(state, registry.PropCharges, charges)
}

func AnchorRefusesRespawn(charges int, forced bool) bool {
	return charges == 0 && !forced
}

func AnchorFlooded(w BlockReader, x, y, z int32) bool {
	if IsWater(w.BlockAt(x, y+1, z)) {
		return true
	}
	for _, d := range [][3]int32{{0, 0, -1}, {-1, 0, 0}, {0, 0, 1}, {1, 0, 0}} {
		if IsWaterThatWouldFlow(w, x+d[0], y+d[1], z+d[2]) {
			return true
		}
	}
	return false
}

type AnchorUseOutcome uint8

const (
	AnchorUsePass AnchorUseOutcome = iota

	AnchorUseBlast

	AnchorUseKeepPoint

	AnchorUseSetPoint
)

func AnchorCanCharge(charges int, holdsGlowstone bool) bool {
	return holdsGlowstone && charges < AnchorMaxCharges
}

func AnchorUse(charges int, mainHand, offHandGlowstone, works, sameSpawn bool) AnchorUseOutcome {
	if mainHand && charges < AnchorMaxCharges && offHandGlowstone {
		return AnchorUsePass
	}
	switch {
	case charges == 0:
		return AnchorUsePass
	case !works:
		return AnchorUseBlast
	case sameSpawn:
		return AnchorUseKeepPoint
	}
	return AnchorUseSetPoint
}
