package rules

import (
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func DoublePlantPlacement(w BlockReader, lower uint16, x, y, z, maxY int32) (placed, upper uint16, ok bool) {
	if y >= maxY || !IsReplaceableState(w.BlockAt(x, y+1, z)) {
		return 0, 0, false
	}
	placedState := halfWithWater(lower, "lower", world.HoldsWater(w.BlockAt(x, y, z)))
	return placedState, DoublePlantUpper(w, lower, x, y, z), true
}

func DoublePlantUpper(w BlockReader, lower uint16, x, y, z int32) uint16 {
	return halfWithWater(lower, "upper", world.HoldsWater(w.BlockAt(x, y+1, z)))
}

func halfWithWater(state uint16, half string, water bool) uint16 {
	state, _ = registry.WithProp(state, registry.PropHalf, half)
	if registry.StateHas(state, registry.PropWaterlogged) {
		state, _ = registry.WithBool(state, registry.PropWaterlogged, water)
	}
	return state
}
