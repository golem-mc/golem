package entity

import (
	"math"
	"strings"

	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type GolemSpawnWorld interface {
	BlockAt(x, y, z int32) uint16
	InBorder(x, z int32) bool
}

const (
	golemSpawnTries = 10
	golemSpawnRange = 8
	golemSpawnDrop  = 6
)

var golemRefusedBlocks = registry.BlocksOf(func(b registry.Block) bool {
	switch b {
	case registry.BlockCobweb, registry.BlockCactus, registry.BlockConduit, registry.BlockIce, registry.BlockTnt,
		registry.BlockGlowstone, registry.BlockBeacon, registry.BlockSeaLantern, registry.BlockFrostedIce,
		registry.BlockTintedGlass, registry.BlockGlass:
		return true
	}
	return b.InGroup(registry.GroupStainedGlass) || (b.InGroup(registry.GroupBars) && strings.Contains(b.Name(), "glass_pane"))
})

func golemStandsOn(state, above uint16) bool {
	b := registry.BlockOf(state)
	if golemRefusedBlocks[b] || b.InGroup(registry.GroupLeaves) {
		return false
	}
	aboveOk := world.IsAirState(above) || blocklogic.FluidOf(above).Kind != blocklogic.FluidNone
	return aboveOk && (registry.IsSolid(state) || b == registry.BlockPowderSnow)
}

func FindVillageGolemSpot(w GolemSpawnWorld, sx, sy, sz float64, intn func(int) int) (int32, int32, int32, bool) {
	for range golemSpawnTries {
		x := int32(math.Floor(sx)) + int32(intn(2*golemSpawnRange+1)-golemSpawnRange)
		z := int32(math.Floor(sz)) + int32(intn(2*golemSpawnRange+1)-golemSpawnRange)
		y, ok := golemSpot(w, x, int32(math.Floor(sy))+golemSpawnDrop, z)
		if ok && w.InBorder(x, z) && golemFits(w, x, y, z) {
			return x, y, z, true
		}
	}
	return 0, 0, 0, false
}

func golemSpot(w GolemSpawnWorld, x, top, z int32) (int32, bool) {
	y := top
	above := w.BlockAt(x, y, z)
	for range 2*golemSpawnDrop + 1 {
		y--
		cur := w.BlockAt(x, y, z)
		if golemStandsOn(cur, above) {
			return y + 1, true
		}
		above = cur
	}
	return 0, false
}

func golemFits(w GolemSpawnWorld, x, y, z int32) bool {
	if !registry.FaceSturdy(w.BlockAt(x, y-1, z), 1, registry.SupportFull) {
		return false
	}
	for dy := int32(1); dy < 3; dy++ {
		if !emptySpawnBlock(TypeIronGolem, w.BlockAt(x, y+dy, z)) {
			return false
		}
	}
	return emptySpawnCell(TypeIronGolem, w.BlockAt(x, y, z), false)
}
