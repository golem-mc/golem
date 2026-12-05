package rules

import (
	"math"
	"strconv"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type PlacementContext struct {
	Face    int32
	Yaw     float32
	Pitch   float32
	CursorX float32
	CursorY float32
	CursorZ float32

	ReplacingClickedOn bool

	Sneaking bool

	Inside bool
}

var sixDirFacing = registry.BlocksOf(func(b registry.Block) bool {
	_, ok := registry.WithProp(b.DefaultState(), registry.PropFacing, "up")
	return ok
})

func PlacementOverrides(block registry.Block, ctx PlacementContext) []registry.PropValue {
	deflt := block.DefaultState()
	var overrides []registry.PropValue
	trapdoorSide := block.InGroup(registry.GroupTrapdoor) && trapdoorSidePlacement(ctx)

	if registry.StateHas(deflt, registry.PropAxis) {
		overrides = append(overrides, registry.PropValue{P: registry.PropAxis, V: axisFromFace(ctx.Face)})
	}
	if registry.StateHas(deflt, registry.PropFacing) {
		switch {
		case nearestLookingBlocks[block]:

			overrides = append(overrides, registry.PropValue{P: registry.PropFacing, V: blocklogic.FaceName(blocklogic.Opposite(orderedByNearest(ctx.Yaw, ctx.Pitch)[0]))})
		case block == registry.BlockHopper:

			overrides = append(overrides, registry.PropValue{P: registry.PropFacing, V: hopperFacingFromFace(ctx.Face)})
		case block.InGroup(registry.GroupDoor), block.InGroup(registry.GroupBed):

			overrides = append(overrides, registry.PropValue{P: registry.PropFacing, V: facingFromLook(ctx.Yaw)})
		case block == registry.BlockAnvil, block == registry.BlockChippedAnvil, block == registry.BlockDamagedAnvil:

			overrides = append(overrides, registry.PropValue{P: registry.PropFacing, V: blocklogic.FaceName(blocklogic.Clockwise(registry.FacingIndex(facingFromLook(ctx.Yaw))))})
		case block == registry.BlockObserver:

			overrides = append(overrides, registry.PropValue{P: registry.PropFacing, V: blocklogic.FaceName(orderedByNearest(ctx.Yaw, ctx.Pitch)[0])})
		case block == registry.BlockCampfire, block == registry.BlockSoulCampfire,
			block == registry.BlockDecoratedPot, block == registry.BlockCalibratedSculkSensor,
			block.InGroup(registry.GroupFenceGate):

			overrides = append(overrides, registry.PropValue{P: registry.PropFacing, V: facingFromLook(ctx.Yaw)})
		case block.InGroup(registry.GroupStairs):

			overrides = append(overrides, registry.PropValue{P: registry.PropFacing, V: facingFromLook(ctx.Yaw)})
		case block.InGroup(registry.GroupTrapdoor):

			if trapdoorSide {
				overrides = append(overrides, registry.PropValue{P: registry.PropFacing, V: facingFromFace(ctx.Face)})
			} else {
				overrides = append(overrides, registry.PropValue{P: registry.PropFacing, V: facingFromPlayer(ctx.Yaw)})
			}
		case sixDirFacing[block]:
			overrides = append(overrides, registry.PropValue{P: registry.PropFacing, V: facingFromFace(ctx.Face)})
		default:
			overrides = append(overrides, registry.PropValue{P: registry.PropFacing, V: facingFromPlayer(ctx.Yaw)})
		}
	}
	if registry.StateHas(deflt, registry.PropType) {

		if isSlab(block) {
			overrides = append(overrides, registry.PropValue{P: registry.PropType, V: typeFromCursor(ctx.Face, ctx.CursorY)})
		}
	}

	if _, _, ok := registry.BlockStateName(deflt); ok {
		if half := registry.StateValue(deflt, registry.PropHalf); half == "top" || half == "bottom" {
			switch {
			case trapdoorSide:

				if ctx.CursorY > 0.5 {
					overrides = append(overrides, registry.PropValue{P: registry.PropHalf, V: "top"})
				} else {
					overrides = append(overrides, registry.PropValue{P: registry.PropHalf, V: "bottom"})
				}
			case block.InGroup(registry.GroupTrapdoor):

				if ctx.Face == protocol.FaceTop {
					overrides = append(overrides, registry.PropValue{P: registry.PropHalf, V: "bottom"})
				} else {
					overrides = append(overrides, registry.PropValue{P: registry.PropHalf, V: "top"})
				}
			default:
				overrides = append(overrides, registry.PropValue{P: registry.PropHalf, V: halfFromFace(ctx.Face, ctx.CursorY)})
			}
		}
	}
	if registry.StateHas(deflt, registry.PropRotation) {
		overrides = append(overrides, registry.PropValue{P: registry.PropRotation, V: rotationFromYaw(ctx.Yaw)})
	}

	if registry.StateHas(deflt, registry.PropShape) && block.InTag(registry.TagIDRails) {
		switch PlayerDirection(ctx.Yaw) {
		case "east", "west":
			overrides = append(overrides, registry.PropValue{P: registry.PropShape, V: "east_west"})
		default:
			overrides = append(overrides, registry.PropValue{P: registry.PropShape, V: "north_south"})
		}
	}
	if block == registry.BlockCrafter {
		overrides = append(overrides, registry.PropValue{P: registry.PropOrientation, V: crafterOrientation(ctx)})
	}
	if block == registry.BlockJigsaw {
		overrides = append(overrides, registry.PropValue{P: registry.PropOrientation, V: jigsawOrientation(ctx)})
	}

	return overrides
}

func BigDripleafPlacementState(w BlockReader, block registry.Block, placed uint16, x, y, z int32) (uint16, bool) {
	if block != registry.BlockBigDripleaf {
		return placed, false
	}
	below := w.BlockAt(x, y-1, z)
	belowBlock := registry.BlockOf(below)
	if belowBlock != registry.BlockBigDripleaf && belowBlock != registry.BlockBigDripleafStem {
		return placed, false
	}
	return registry.WithProp(placed, registry.PropFacing, registry.StateValue(below, registry.PropFacing))
}

func crafterOrientation(ctx PlacementContext) string {
	front := blocklogic.Opposite(orderedByNearest(ctx.Yaw, ctx.Pitch)[0])
	top := dirUp
	switch front {
	case dirUp:
		top = registry.FacingIndex(PlayerDirection(ctx.Yaw))
	case dirDown:
		top = blocklogic.Opposite(registry.FacingIndex(PlayerDirection(ctx.Yaw)))
	}
	return blocklogic.FaceName(front) + "_" + blocklogic.FaceName(top)
}

func jigsawOrientation(ctx PlacementContext) string {
	front := facingFromFace(ctx.Face)
	top := "up"
	if front == "up" || front == "down" {
		top = blocklogic.FaceName(blocklogic.Opposite(registry.FacingIndex(PlayerDirection(ctx.Yaw))))
	}
	return front + "_" + top
}

func isSlab(b registry.Block) bool { return b.InGroup(registry.GroupSlab) }

func axisFromFace(face int32) string {
	switch face {
	case protocol.FaceTop, protocol.FaceBottom:
		return "y"
	case protocol.FaceNorth, protocol.FaceSouth:
		return "z"
	default:
		return "x"
	}
}

func facingFromFace(face int32) string {
	switch face {
	case protocol.FaceBottom:
		return "down"
	case protocol.FaceTop:
		return "up"
	case protocol.FaceNorth:
		return "north"
	case protocol.FaceSouth:
		return "south"
	case protocol.FaceWest:
		return "west"
	default:
		return "east"
	}
}

var nearestLookingBlocks = registry.BlocksOf(func(b registry.Block) bool {
	switch b {
	case registry.BlockBarrel, registry.BlockChainCommandBlock, registry.BlockCommandBlock,
		registry.BlockDispenser, registry.BlockDropper, registry.BlockPiston,
		registry.BlockRepeatingCommandBlock, registry.BlockStickyPiston:
		return true
	}
	return false
})

func hopperFacingFromFace(face int32) string {
	switch face {
	case protocol.FaceTop:
		return "down"
	case protocol.FaceBottom:
		return "down"
	case protocol.FaceNorth:
		return "south"
	case protocol.FaceSouth:
		return "north"
	case protocol.FaceWest:
		return "east"
	default:
		return "west"
	}
}

func PlayerDirection(yaw float32) string {
	deg := math.Mod(float64(yaw), 360)
	if deg < 0 {
		deg += 360
	}
	switch {
	case deg < 45 || deg >= 315:
		return "south"
	case deg < 135:
		return "west"
	case deg < 225:
		return "north"
	default:
		return "east"
	}
}

func facingFromPlayer(yaw float32) string {
	return blocklogic.FaceName(blocklogic.Opposite(registry.FacingIndex(PlayerDirection(yaw))))
}

func facingFromLook(yaw float32) string {
	return PlayerDirection(yaw)
}

func typeFromCursor(face int32, cursorY float32) string {
	if face == protocol.FaceBottom {
		return "top"
	}
	if face == protocol.FaceTop {
		return "bottom"
	}
	if cursorY > 0.5 {
		return "top"
	}
	return "bottom"
}

func halfFromFace(face int32, cursorY float32) string {
	if face == protocol.FaceBottom {
		return "top"
	}
	if face == protocol.FaceTop {
		return "bottom"
	}
	if cursorY > 0.5 {
		return "top"
	}
	return "bottom"
}

func trapdoorSidePlacement(ctx PlacementContext) bool {
	if ctx.ReplacingClickedOn {
		return false
	}
	switch ctx.Face {
	case protocol.FaceBottom, protocol.FaceTop:
		return false
	}
	return true
}

func rotationFromYaw(yaw float32) string {

	deg := math.Mod(float64(yaw)+360, 360)

	r := int(math.Round(deg/22.5)) % 16
	if r < 0 {
		r += 16
	}
	return strconv.Itoa(r)
}

func DoorStateWithHinge(w BlockReader, placed uint16, ctx PlacementContext, x, y, z int32) (uint16, bool) {
	if !registry.StateHas(placed, registry.PropHinge) {
		return placed, false
	}

	place := registry.FacingIndex(facingFromLook(ctx.Yaw))
	left, right := blocklogic.CounterClockwise(place), blocklogic.Clockwise(place)
	balance := 0
	for _, side := range [2]struct{ d, weight int }{
		{left, -1},
		{right, 1},
	} {
		for _, dy := range [2]int32{0, 1} {
			if world.CollisionFull(w.BlockAt(x+dirDeltas[side.d][0], y+dy, z+dirDeltas[side.d][2])) {
				balance += side.weight
			}
		}
	}
	doorLeft := lowerDoorAt(w, x, y, z, left)
	doorRight := lowerDoorAt(w, x, y, z, right)

	hinge := "left"
	if doorLeft && !doorRight || balance > 0 {
		hinge = "right"
	} else if (!doorRight || doorLeft) && balance >= 0 {

		clickX, clickZ := ctx.CursorX, ctx.CursorZ
		if !ctx.ReplacingClickedOn {
			off := protocol.FaceOffset[ctx.Face]
			clickX -= float32(off[0])
			clickZ -= float32(off[2])
		}
		stepX, stepZ := dirDeltas[place][0], dirDeltas[place][2]
		if stepX < 0 && clickZ < 0.5 || stepX > 0 && clickZ > 0.5 ||
			stepZ < 0 && clickX > 0.5 || stepZ > 0 && clickX < 0.5 {
			hinge = "right"
		}
	}
	return registry.WithProp(placed, registry.PropHinge, hinge)
}

func DoorStateWithPower(placed uint16, powered bool) uint16 {
	if !registry.StateHas(placed, registry.PropOpen) {
		return placed
	}
	s, _ := registry.WithProps(placed,
		registry.PropValue{P: registry.PropOpen, V: strconv.FormatBool(powered)},
		registry.PropValue{P: registry.PropPowered, V: strconv.FormatBool(powered)},
	)
	return s
}

func lowerDoorAt(w BlockReader, x, y, z int32, d int) bool {
	state := w.BlockAt(x+dirDeltas[d][0], y, z+dirDeltas[d][2])
	return registry.BlockOf(state).InGroup(registry.GroupDoor) && registry.StateValue(state, registry.PropHalf) == "lower"
}

func WaterloggedForPlacement(w BlockReader, block registry.Block, placed uint16, x, y, z int32) (uint16, bool) {
	if !registry.StateHas(block.DefaultState(), registry.PropWaterlogged) {
		return placed, false
	}
	if block.Type() == registry.BlockTypeLight {
		return placed, false
	}
	if registry.BlockOf(w.BlockAt(x, y, z)) == block {
		return placed, false
	}
	water := waterAt(w, x, y, z)
	if fullWaterFluid(block) {
		water = waterFullAt(w, x, y, z)
	}
	if registry.BlockOf(placed).InTag(registry.TagIDCampfires) {

		s, _ := registry.WithProps(placed,
			registry.PropValue{P: registry.PropSignalFire, V: strconv.FormatBool(registry.BlockOf(w.BlockAt(x, y-1, z)) == registry.BlockHayBlock)},
			registry.PropValue{P: registry.PropWaterlogged, V: strconv.FormatBool(water)},
			registry.PropValue{P: registry.PropLit, V: strconv.FormatBool(!water)},
		)
		return s, true
	}
	return registry.WithBool(placed, registry.PropWaterlogged, water)
}

func ConcretePowderState(w BlockReader, powder registry.Block, x, y, z int32) (uint16, bool) {
	concrete, isPowder := powder.Concrete()
	if !isPowder {
		return 0, false
	}
	if !world.HoldsWater(w.BlockAt(x, y, z)) && !world.ConcretePowderTouchesLiquid(w, x, y, z) {
		return 0, false
	}
	return concrete.DefaultState(), true
}

func BlockStateFromItemComponent(placed uint16, props map[string]string) uint16 {
	if len(props) == 0 {
		return placed
	}
	state := placed
	for key, value := range props {
		if p, ok := registry.PropNamed(key); ok {
			state, _ = registry.WithProp(state, p, value)
		}
	}
	return state
}

func fullWaterFluid(b registry.Block) bool {
	switch b.Type() {
	case registry.BlockTypeCoralPlant, registry.BlockTypeCoralFan, registry.BlockTypeCoralWallFan,
		registry.BlockTypeBaseCoralPlant, registry.BlockTypeBaseCoralFan, registry.BlockTypeBaseCoralWallFan,
		registry.BlockTypeConduit:
		return true
	}
	return false
}
