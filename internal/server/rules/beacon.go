package rules

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

const NoBeaconEffect = -1

func BeaconValidateEffects(primary, secondary int32, levels int) bool {
	if secondary != NoBeaconEffect && levels < 4 {
		return false
	}
	required := registry.BeaconEffectLevels(primary)
	if required > levels {
		return false
	}
	secondRequired := registry.BeaconEffectLevels(secondary)
	if secondRequired > levels {
		return false
	}
	if required >= 4 {
		return false
	}
	return secondRequired == 0 || secondRequired >= 4 || primary == secondary
}

func BeaconPyramidLevel(w BlockReader, x, y, z, minY int32) int {
	levels := 0
	for step := int32(1); step <= 4; step++ {
		layerY := y - step
		if layerY < minY {
			break
		}
		whole := true
	squares:
		for lx := x - step; lx <= x+step; lx++ {
			for lz := z - step; lz <= z+step; lz++ {
				if !registry.BlockOf(w.BlockAt(lx, layerY, lz)).InTag(registry.TagIDBeaconBaseBlocks) {
					whole = false
					break squares
				}
			}
		}
		if !whole {
			break
		}
		levels = int(step)
	}
	return levels
}

var beaconBeamBlocks = registry.BlocksOf(func(b registry.Block) bool {
	return b == registry.BlockBeacon || b.InGroup(registry.GroupStainedGlass)
})

const BeaconScanBlocksPerTick = 10

type BeaconScan struct {
	LastCheckY int32
	HasSection bool
}

func BeaconScanStep(w BlockReader, scan *BeaconScan, x, y, z, top int32) (done bool) {
	var checkY int32
	if scan.LastCheckY < y {
		checkY = y
		scan.HasSection = false
		scan.LastCheckY = y - 1
	} else {
		checkY = scan.LastCheckY + 1
	}
	for i := 0; i < BeaconScanBlocksPerTick && checkY <= top; i++ {
		state := w.BlockAt(x, checkY, z)
		block := registry.BlockOf(state)
		switch {
		case beaconBeamBlocks[block]:
			scan.HasSection = true
		case scan.HasSection && (registry.LightDampening(state) < 15 || block == registry.BlockBedrock):
		default:
			scan.HasSection = false
			scan.LastCheckY = top
			return true
		}
		checkY++
		scan.LastCheckY++
	}
	return scan.LastCheckY >= top
}

func BeaconRange(levels int) float64 {
	return float64(levels*10 + 10)
}

func BeaconEffectDuration(levels int) int32 {
	return int32((9 + levels*2) * 20)
}

func BeaconEffectAmplifier(levels int, primary, secondary int32) int32 {
	if levels >= 4 && primary == secondary {
		return 1
	}
	return 0
}

func BeaconReachBounds(reach float64, height int32, bx, by, bz int32) (lo, hi [3]float64) {
	lo = [3]float64{float64(bx) - reach, float64(by) - reach, float64(bz) - reach}
	hi = [3]float64{float64(bx) + 1 + reach, float64(by) + 1 + reach + float64(height), float64(bz) + 1 + reach}
	return lo, hi
}

const BeaconUpdateTicks = 80

func BeaconEncodeEffect(effect int32) int32 {
	if effect < 0 {
		return 0
	}
	return effect + 1
}

func BeaconProps(levels int, primary, secondary int32) [protocol.BeaconPropertyCount]int32 {
	return [protocol.BeaconPropertyCount]int32{
		protocol.BeaconPropertyLevels:    int32(levels),
		protocol.BeaconPropertyPrimary:   BeaconEncodeEffect(primary),
		protocol.BeaconPropertySecondary: BeaconEncodeEffect(secondary),
	}
}

func BeaconAppliesSecondary(levels int, primary, secondary int32) bool {
	return secondary >= 0 && levels >= 4 && secondary != primary
}
