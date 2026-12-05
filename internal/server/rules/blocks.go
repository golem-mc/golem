package rules

import (
	"math"

	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

const airState uint16 = 0

func IsWater(state uint16) bool {
	return blocklogic.FluidOf(state).Kind == blocklogic.FluidWater
}

func IsWaterBlock(state uint16) bool {
	return registry.BlockOf(state) == registry.BlockWater
}

func IsWaterThatWouldFlow(w BlockReader, x, y, z int32) bool {
	f := blocklogic.FluidOf(w.BlockAt(x, y, z))
	if f.Kind != blocklogic.FluidWater {
		return false
	}
	if f.IsSource() {
		return true
	}

	amount := blocklogic.FluidAmount(int(f.Level))
	if amount < 2 {
		return false
	}
	return !IsWater(w.BlockAt(x, y-1, z))
}

func IsBubbleColumn(state uint16) bool {
	return registry.BlockOf(state) == registry.BlockBubbleColumn
}

func IsClimbable(state uint16, below func() uint16) bool {
	b := registry.BlockOf(state)
	if b.InTag(climbableBlocks) {
		return true
	}
	if !trapdoorBlocks[b] || !registry.StateBool(state, registry.PropOpen) {
		return false
	}
	under := below()
	return registry.BlockOf(under) == registry.BlockLadder &&
		registry.StateValue(under, registry.PropFacing) == registry.StateValue(state, registry.PropFacing)
}

func ClimbableAt(w BlockReader, x, y, z float64) bool {
	return ClimbableFrom(w, w.BlockAt(int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z))), x, y, z)
}

func ClimbableFrom(w BlockReader, state uint16, x, y, z float64) bool {
	return IsClimbable(state, func() uint16 {
		return w.BlockAt(int32(math.Floor(x)), int32(math.Floor(y))-1, int32(math.Floor(z)))
	})
}

var (
	climbableBlocks = registry.BlockTagOf("minecraft:climbable")
	trapdoorBlocks  = registry.BlocksInGroup(registry.GroupTrapdoor)

	bedBlocks = registry.BlocksOf(func(b registry.Block) bool {
		return b.InGroup(registry.GroupBed) && b != registry.BlockStrawBed
	})
)

func PossibleToRespawnInThis(state uint16) bool {
	if _, _, ok := registry.BlockStateName(state); !ok {
		return false
	}
	block := registry.BlockOf(state)
	switch block.Type() {
	case registry.BlockTypeStandingSign, registry.BlockTypeWallSign,
		registry.BlockTypeCeilingHangingSign, registry.BlockTypeWallHangingSign,
		registry.BlockTypeBanner, registry.BlockTypeWallBanner, registry.BlockTypePressurePlate:
		return true
	}
	return !registry.IsSolid(state) && !isLiquid(block)
}

func isLiquid(b registry.Block) bool {
	return b.Type() == registry.BlockTypeLiquid
}

func BlockFriction(state uint16) float64 {
	switch registry.BlockOf(state) {
	case registry.BlockIce, registry.BlockPackedIce:
		return 0.98
	case registry.BlockBlueIce:
		return 0.989
	case registry.BlockSlimeBlock:
		return 0.8
	}
	return 0.6
}

func SlimeStepScale(vy float64) (float64, bool) {
	if a := math.Abs(vy); a < 0.1 {
		return 0.4 + a*0.2, true
	}
	return 0, false
}

func BlockSpeedFactor(state uint16) float64 {
	if b := registry.BlockOf(state); b == registry.BlockSoulSand || b == registry.BlockHoneyBlock {
		return float64(float32(0.4))
	}
	return 1
}

func BlockJumpFactor(state uint16) float64 {
	if registry.BlockOf(state) == registry.BlockHoneyBlock {
		return 0.5
	}
	return 1
}

func IsReplaceableState(state uint16) bool {
	if state == airState {
		return true
	}
	return registry.BlockOf(state).IsReplaceable()
}

func CanBeReplacedByFluid(state uint16) bool {
	return IsReplaceableState(state) || !registry.IsSolid(state)
}

func BlockPlaceSound(b registry.Block) registry.Sound {
	if place := registry.BlockSoundGroup(b).Place; place != registry.SoundNone {
		return place
	}
	return registry.SoundBlockStonePlace
}

func BlockPlaceSoundLevels(b registry.Block) (volume, pitch float32) {
	t := registry.BlockSoundType(b)
	if t.Place == registry.SoundNone {
		return 1.0, 0.8
	}
	return (t.Volume + 1) / 2, t.Pitch * 0.8
}

func SolidBucketPlaceSound(item registry.Item) (registry.Sound, bool) {
	if item == registry.ItemPowderSnowBucket {
		return registry.SoundItemBucketEmptyPowderSnow, true
	}
	return registry.SoundNone, false
}

func BlockFallSound(b registry.Block) (registry.Sound, float32, float32, bool) {
	t := registry.BlockSoundType(b)
	if t.Fall == registry.SoundNone || t.Fall == registry.SoundIntentionallyEmpty {
		return registry.SoundNone, 0, 0, false
	}
	return t.Fall, t.Volume * 0.5, t.Pitch * 0.75, true
}

func BlockStepSound(state uint16) (event registry.Sound, volume, pitch float32, ok bool) {
	sound := registry.BlockSoundType(registry.BlockOf(state))
	return sound.Step, sound.Volume, sound.Pitch, sound.Step != registry.SoundNone
}

func IsStateClimbable(state uint16) bool {
	b := registry.BlockOf(state)
	return b.InTag(climbableBlocks) || b == registry.BlockPowderSnow
}

func BubbleColumnDrag(state uint16) (drag, ok bool) {
	if registry.BlockOf(state) != registry.BlockBubbleColumn {
		return false, false
	}
	return registry.StateBool(state, registry.PropDrag), true
}

func BubbleColumnInsideSpeed(vy float64, drag bool) float64 {
	if drag {
		return math.Max(-0.3, vy-0.03)
	}
	return math.Min(0.7, vy+0.06)
}

func BubbleColumnAboveSpeed(vy float64, drag bool) float64 {
	if drag {
		return math.Max(-0.9, vy-0.03)
	}
	return math.Min(1.8, vy+0.1)
}

func BlockBounceRestitution(state uint16, living bool) float64 {
	var r float32
	switch b := registry.BlockOf(state); {
	case b == registry.BlockSlimeBlock:
		r = 1.0
	case bedBlocks[b], b == registry.BlockShelfMushroom:
		r = 0.75
	default:
		return 0
	}
	if !living {
		r *= 0.8
	}
	return float64(r)
}

func BounceSound(state uint16) registry.Sound {
	if registry.BlockOf(state) == registry.BlockShelfMushroom {
		return registry.SoundBlockShelfMushroomBounce
	}
	return registry.SoundNone
}

func BouncedFall(vy, moved, gravity, airDrag, restitution float64) float64 {
	if restitution <= 0 || -vy <= gravity {
		return 0
	}
	return RestitutedMovement(vy, moved, gravity, airDrag, restitution)
}

func RestitutedMovement(v, moved, gravity, airDrag, restitution float64) float64 {
	portion := moved / v
	drag := 1 + portion*(airDrag-1)
	return (portion*gravity - v) * drag * restitution
}
