package rules

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

var countProperties = [...]registry.Prop{
	registry.PropSegmentAmount,
	registry.PropFlowerAmount,
	registry.PropCandles,
	registry.PropPickles,
	registry.PropEggs,
}

func countProperty(state uint16) (registry.Prop, bool) {
	for _, p := range countProperties {
		if registry.StateHas(state, p) {
			return p, true
		}
	}
	return 0, false
}

func CanBeReplaced(state uint16, item registry.Block, ctx PlacementContext) bool {
	if state == airState {
		return true
	}
	block := registry.BlockOf(state)
	same := item == block
	switch {
	case isSlab(block):
		return slabCanBeReplaced(registry.StateValue(state, registry.PropType), same, ctx)
	case block == registry.BlockVine:

		if vineFaces(state) < 5 {
			return true
		}
	case isMultiface(block):

		return !same || hasVacantFace(state)
	case block == registry.BlockSnow:
		layers, _ := registry.StateInt(state, registry.PropLayers)
		if same && layers < 8 {
			if ctx.ReplacingClickedOn {
				return ctx.Face == protocol.FaceTop
			}
			return true
		}
		return layers == 1
	case block == registry.BlockScaffolding:

		return same
	}
	if p, ok := countProperty(state); ok && same && !ctx.Sneaking {
		if n, ok := registry.StateInt(state, p); ok && n < 4 {
			return true
		}
	}

	return registry.BlockOf(state).IsReplaceable() && !same
}

func hasVacantFace(state uint16) bool {
	for _, p := range [...]registry.Prop{registry.PropDown, registry.PropUp, registry.PropNorth, registry.PropSouth, registry.PropWest, registry.PropEast} {
		if registry.StateHas(state, p) && !registry.StateBool(state, p) {
			return true
		}
	}
	return false
}

func slabCanBeReplaced(typ string, same bool, ctx PlacementContext) bool {
	if typ == "double" || !same {
		return false
	}
	if !ctx.ReplacingClickedOn {
		return true
	}
	above := ctx.CursorY > 0.5
	horizontal := ctx.Face >= protocol.FaceNorth
	if typ == "bottom" {
		return ctx.Face == protocol.FaceTop || above && horizontal
	}
	return ctx.Face == protocol.FaceBottom || !above && horizontal
}

func StackedPlacementState(w BlockReader, block registry.Block, placed uint16, x, y, z int32) (uint16, bool) {
	curState := w.BlockAt(x, y, z)
	if registry.BlockOf(curState) == block {
		switch {
		case isSlab(block):
			s, _ := registry.WithProp(curState, registry.PropType, "double")
			return registry.WithBool(s, registry.PropWaterlogged, false)
		case block == registry.BlockSnow:
			n, _ := registry.StateInt(curState, registry.PropLayers)
			return registry.WithInt(curState, registry.PropLayers, min(8, n+1))
		default:
			if p, ok := countProperty(curState); ok {
				n, ok := registry.StateInt(curState, p)
				if !ok {
					return placed, false
				}
				return registry.WithInt(curState, p, min(4, n+1))
			}
			return placed, false
		}
	}
	if !isSlab(block) && !registry.StateHas(block.DefaultState(), registry.PropCandles) && block != registry.BlockSeaPickle {
		return placed, false
	}
	return registry.WithBool(placed, registry.PropWaterlogged, waterAt(w, x, y, z))
}
