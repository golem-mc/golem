package rules

import (
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

func BucketFluidSource(state uint16) (registry.Block, bool) {
	f := blocklogic.FluidOf(state)
	if !f.Pure || !f.IsSource() {
		return 0, false
	}
	return registry.BlockOf(state), true
}

func BucketScoopable(state uint16) bool {
	if _, ok := BucketFluidSource(state); ok {
		return true
	}
	if _, ok := BubbleColumnDrag(state); ok {
		return true
	}
	return registry.StateBool(state, registry.PropWaterlogged)
}

func WithWaterlogged(state uint16, on bool) (uint16, bool) {
	next, ok := registry.WithBool(state, registry.PropWaterlogged, on)
	if !ok {
		return 0, false
	}
	return next, true
}

func BucketScoopTarget(state uint16) (after uint16, fluid registry.Block, ok bool) {
	if fluid, ok := BucketFluidSource(state); ok {
		return airState, fluid, true
	}

	if _, ok := BubbleColumnDrag(state); ok {
		return airState, registry.BlockWater, true
	}
	if registry.BlockOf(state) == registry.BlockPowderSnow {
		return airState, registry.BlockPowderSnow, true
	}
	if !registry.StateBool(state, registry.PropWaterlogged) {
		return 0, 0, false
	}
	dry, ok := WithWaterlogged(state, false)
	if !ok {
		return 0, 0, false
	}
	return dry, registry.BlockWater, true
}

func CanPlaceLiquid(fluid registry.Block, state uint16, sneaking, creative bool) (uint16, bool) {
	if fluid != registry.BlockWater || sneaking {
		return 0, false
	}
	if registry.BlockOf(state) == registry.BlockBarrier && !creative {
		return 0, false
	}
	next, _, ok := PlaceLiquidWater(state)
	return next, ok
}

func PlaceLiquidWater(state uint16) (next uint16, sound registry.Sound, ok bool) {
	if registry.StateValue(state, registry.PropType) == "double" {
		return 0, registry.SoundNone, false
	}
	return blocklogic.PlaceWater(state)
}
