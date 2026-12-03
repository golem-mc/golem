package rules

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

// The beacon's decisions: pyramid level, a clear beam, and which choices a
// level allows. Applying effects to players is the server's.

// NoBeaconEffect is the effect ID of a side no choice was made for; -1
// because zero is speed's own ID.
const NoBeaconEffect = -1

// BeaconValidateEffects reports whether a beacon of levels may hold the
// choices: a secondary needs level 4 or to equal the primary, nothing above
// what the levels offer, and never regeneration as primary. An unset pair
// passes, clearing the choices.
// vanilla: BeaconBlockEntity.validateEffects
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

// BeaconPyramidLevel counts unbroken base layers under a beacon at (x, y,
// z): 3x3, 5x5, 7x7, 9x9; 0 for a gap in the first.
// vanilla: BeaconBlockEntity.updateBase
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

// beaconBeamBlocks are the blocks that extend a beam's coloured sections
// without stopping it. Stained glass panes are left out: a scan reaches a
// cell above the beacon only with a section already held, where a pane passes
// as any light-passing block does.
var beaconBeamBlocks = registry.BlocksOf(func(b registry.Block) bool {
	return b == registry.BlockBeacon || b.InGroup(registry.GroupStainedGlass)
})

// BeaconScanBlocksPerTick is how many cells of the column a beacon checks in
// one tick. vanilla: BeaconBlockEntity.BLOCKS_CHECK_PER_TICK
const BeaconScanBlocksPerTick = 10

// BeaconScan is a beacon's in-progress beam scan: the last cell checked and
// whether the scan holds a beam section. A fresh beacon's cursor is minY-1,
// not the zero value, or a beacon at Y=0 would be skipped.
// vanilla: BeaconBlockEntity.lastCheckY, checkingBeamSections
type BeaconScan struct {
	LastCheckY int32
	HasSection bool
}

// BeaconScanStep advances the scan by up to ten cells of the column above a
// beacon at (x, y, z) and reports whether the scan has reached top (the first
// free Y of the WORLD_SURFACE heightmap), so its result is ready to publish;
// the caller then resets LastCheckY to minY-1. A fully light-occluding block,
// bedrock excepted, empties the scan and ends it.
// vanilla: BeaconBlockEntity.tick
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

// BeaconRange is how far a beacon of the given level reaches, the blocks
// around its own a cycle applies its effects in.
// vanilla: BeaconBlockEntity.applyEffects (levels * 10 + 10)
func BeaconRange(levels int) float64 {
	return float64(levels*10 + 10)
}

// BeaconEffectDuration is how long one cycle's application of a beacon's
// effects lasts, in ticks: eleven seconds at one level, two more per level
// above it. vanilla: BeaconBlockEntity.applyEffects ((9 + levels * 2) * 20)
func BeaconEffectDuration(levels int) int32 {
	return int32((9 + levels*2) * 20)
}

// BeaconEffectAmplifier is the tier the primary applies at: the second only
// when a fourth level feeds it with its own choice as well.
// vanilla: BeaconBlockEntity.applyEffects
func BeaconEffectAmplifier(levels int, primary, secondary int32) int32 {
	if levels >= 4 && primary == secondary {
		return 1
	}
	return 0
}

// BeaconReachBounds is the beacon's block inflated by reach and extended
// upward by the dimension height, as min and max corners; a player box
// counts when it strictly overlaps them (BoxesIntersect).
// vanilla: BeaconBlockEntity.applyEffects
// (AABB(worldPos).inflate(range).expandTowards(0, height, 0))
func BeaconReachBounds(reach float64, height int32, bx, by, bz int32) (lo, hi [3]float64) {
	lo = [3]float64{float64(bx) - reach, float64(by) - reach, float64(bz) - reach}
	hi = [3]float64{float64(bx) + 1 + reach, float64(by) + 1 + reach + float64(height), float64(bz) + 1 + reach}
	return lo, hi
}

// BeaconUpdateTicks is the interval the beacon counts its pyramid and
// applies its choices on, in ticks of the game time every dimension
// shares. vanilla: BeaconBlockEntity.tick (gameTime % 80)
const BeaconUpdateTicks = 80

// BeaconEncodeEffect is the effect ID the window's property carries: the
// mob effect's own ID plus one, zero for the none an unset side is.
// vanilla: BeaconMenu.encodeEffect
func BeaconEncodeEffect(effect int32) int32 {
	if effect < 0 {
		return 0
	}
	return effect + 1
}

// BeaconProps is what the window draws itself with, in the property form
// the wire wants: the level counted and the two choices.
func BeaconProps(levels int, primary, secondary int32) [protocol.BeaconPropertyCount]int32 {
	return [protocol.BeaconPropertyCount]int32{
		protocol.BeaconPropertyLevels:    int32(levels),
		protocol.BeaconPropertyPrimary:   BeaconEncodeEffect(primary),
		protocol.BeaconPropertySecondary: BeaconEncodeEffect(secondary),
	}
}

// BeaconAppliesSecondary reports whether a cycle applies the secondary as
// an effect of its own: a fourth level, a choice made, and not the primary's
// own effect again. vanilla: BeaconBlockEntity.applyEffects
func BeaconAppliesSecondary(levels int, primary, secondary int32) bool {
	return secondary >= 0 && levels >= 4 && secondary != primary
}
