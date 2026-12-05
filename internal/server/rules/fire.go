package rules

import (
	"math"

	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

func FireSurvivesAt(w FireWorld, x, y, z int32) bool {
	floor := w.VoidY()
	return blocklogic.FireSurvivesAt(w, x, y, z, floor, floor)
}

func FireStateForPlacement(w FireWorld, x, y, z int32) uint16 {
	return blocklogic.FireStateAt(w, x, y, z, math.MinInt32, 0)
}

func fireNeighborShapedState(w BlockReader, state uint16, x, y, z int32) uint16 {
	if !blocklogic.FireSurvivesAt(w, x, y, z, math.MinInt32, math.MinInt32) {

		return state
	}
	age, _ := registry.StateInt(state, registry.PropAge)
	return blocklogic.FireStateAt(w, x, y, z, math.MinInt32, age)
}
