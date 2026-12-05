package rules

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	LevelEventExtinguishFire = 1009
	LevelEventWaxOn          = 3003
	LevelEventWaxOff         = 3004
	LevelEventScrape         = 3005
)

const SoundWaxOn = registry.SoundItemHoneycombWaxOn

type ToolUse struct {
	State    uint16
	Consumes bool
	Sound    registry.Sound

	LevelEvent int32

	PartnerDX, PartnerDZ int32
	HasPartner           bool
}

func AxeConversion(state uint16) (ToolUse, bool) {
	block := registry.BlockOf(state)
	var use ToolUse
	var ok bool
	if stripped, found := block.Stripped(); found {
		use.State, ok = registry.WithProps(stripped.DefaultState(), registry.PropValue{P: registry.PropAxis, V: registry.StateValue(state, registry.PropAxis)})
		use.Sound = registry.SoundItemAxeStrip
	} else if less, found := block.Scraped(); found {
		use.State, ok = registry.WithPropertiesOf(less, state)
		use.Sound, use.LevelEvent = registry.SoundItemAxeScrape, LevelEventScrape
	} else if bare, found := block.Unwaxed(); found {
		use.State, ok = registry.WithPropertiesOf(bare, state)
		use.Sound, use.LevelEvent = registry.SoundItemAxeWaxOff, LevelEventWaxOff
	}
	if !ok {
		return ToolUse{}, false
	}
	if use.LevelEvent != 0 && registry.BlockOf(state).InTag(registry.TagIDCopperChests) {
		use.PartnerDX, use.PartnerDZ, use.HasPartner = world.ChestConnectedOffset(state)
	}
	return use, true
}

func TransformHeldBackByShield(hand int32, offHand protocol.ItemStack, sneaking bool) bool {
	if hand != protocol.HandMain || offHand.Empty() || sneaking {
		return false
	}
	_, blocks := registry.StackBlocksAttacks(offHand)
	return blocks
}

func ShovelConversion(w BlockReader, x, y, z, face int32, heldBack bool) (ToolUse, bool) {
	if face == protocol.FaceBottom {
		return ToolUse{}, false
	}
	cur := w.BlockAt(x, y, z)
	if flat, ok := registry.BlockOf(cur).Flattened(); ok && !heldBack {
		if above := w.BlockAt(x, y+1, z); world.IsKnownAirState(above) {
			return ToolUse{State: flat.DefaultState(), Sound: registry.SoundItemShovelFlatten}, true
		}
	}
	return ToolUse{}, false
}

func MudConversion(state uint16, face int32) (uint16, bool) {
	if face == protocol.FaceBottom {
		return 0, false
	}
	if !registry.BlockOf(state).InTag(registry.TagIDConvertibleToMud) {
		return 0, false
	}
	return registry.BlockMud.DefaultState(), true
}

func WaterDowseCells(x, y, z, face int32) [6][3]int32 {
	off := protocol.FaceOffset[face]
	ex, ey, ez := x+off[0], y+off[1], z+off[2]
	return [6][3]int32{
		{ex, ey, ez},
		{x, y, z},
		{ex + 1, ey, ez}, {ex - 1, ey, ez},
		{ex, ey, ez + 1}, {ex, ey, ez - 1},
	}
}

func DowseFire(state uint16) (newState uint16, levelEvent int32, candle, ok bool) {
	if b := registry.BlockOf(state); b == registry.BlockFire || b == registry.BlockSoulFire {
		return 0, 0, false, true
	}
	if registry.BlockOf(state).InTag(registry.TagIDCampfires) {
		if !registry.StateLit(state) {
			return 0, 0, false, false
		}
		st, found := registry.WithBool(state, registry.PropLit, false)
		return st, LevelEventExtinguishFire, false, found
	}

	if st, out := CandleOut(state, 1); out {
		return st, 0, true, true
	}
	return 0, 0, false, false
}

var horizontalSteps = map[string][2]int32{"north": {0, -1}, "south": {0, 1}, "west": {-1, 0}, "east": {1, 0}}

func PumpkinCarve(face int32, yaw float32) (state uint16, dx, dz int32) {
	facing := facingFromPlayer(yaw)
	if face != protocol.FaceTop && face != protocol.FaceBottom {
		off := protocol.FaceOffset[face]
		for name, s := range horizontalSteps {
			if s == [2]int32{off[0], off[2]} {
				facing = name
			}
		}
	}
	state, _ = registry.WithProp(registry.BlockCarvedPumpkin.DefaultState(), registry.PropFacing, facing)
	return state, horizontalSteps[facing][0], horizontalSteps[facing][1]
}

func HoneycombWax(state uint16) (ToolUse, bool) {
	waxed, ok := registry.BlockOf(state).Waxed()
	if !ok {
		return ToolUse{}, false
	}
	use := ToolUse{Sound: SoundWaxOn, LevelEvent: LevelEventWaxOn, Consumes: true}
	if use.State, ok = registry.WithPropertiesOf(waxed, state); !ok {
		return ToolUse{}, false
	}
	if registry.BlockOf(state).InTag(registry.TagIDCopperChests) {
		use.PartnerDX, use.PartnerDZ, use.HasPartner = world.ChestConnectedOffset(state)
	}
	return use, true
}

func FlintLight(state uint16) (uint16, bool) {
	if registry.StateValue(state, registry.PropLit) != "false" {
		return 0, false
	}
	switch {
	case registry.BlockOf(state).InTag(registry.TagIDCampfires), registry.BlockOf(state).InTag(registry.TagIDCandles):
		if registry.StateValue(state, registry.PropWaterlogged) != "false" {
			return 0, false
		}
	case registry.BlockOf(state).InTag(registry.TagIDCandleCakes):
	default:
		return 0, false
	}
	return registry.WithBool(state, registry.PropLit, true)
}

type BerryPick struct {
	Table string
	After uint16
	Sound registry.Sound
	Loot  LootContext
}

func BerryHarvest(state uint16, boneMeal bool) (BerryPick, bool) {
	var pick BerryPick
	var ok bool

	pick.Loot = LootContext{BlockState: state, HasBlock: true}
	age := registry.StateValue(state, registry.PropAge)
	switch {
	case registry.BlockOf(state) == registry.BlockSweetBerryBush && (age == "2" || age == "3"):
		if boneMeal && age != "3" {
			return BerryPick{}, false
		}
		pick.After, ok = registry.WithInt(state, registry.PropAge, 1)
		pick.Table, pick.Sound = "minecraft:harvest/sweet_berry_bush", registry.SoundBlockSweetBerryBushPickBerries
	case (registry.BlockOf(state) == registry.BlockCaveVines || registry.BlockOf(state) == registry.BlockCaveVinesPlant) && registry.StateBool(state, registry.PropBerries):
		pick.After, ok = registry.WithBool(state, registry.PropBerries, false)
		pick.Table, pick.Sound = "minecraft:harvest/cave_vine", registry.SoundBlockCaveVinesPickBerries
	default:
		return BerryPick{}, false
	}
	if !ok {
		return BerryPick{}, false
	}
	return pick, true
}

func ShearsTrim(state uint16) (ToolUse, bool) {
	switch registry.BlockOf(state) {
	case registry.BlockKelp, registry.BlockWeepingVines, registry.BlockTwistingVines, registry.BlockCaveVines:
	default:
		return ToolUse{}, false
	}
	if registry.StateValue(state, registry.PropAge) == "25" {
		return ToolUse{}, false
	}
	use := ToolUse{Sound: registry.SoundBlockGrowingPlantCrop}
	var ok bool
	use.State, ok = registry.WithInt(state, registry.PropAge, 25)
	return use, ok
}
