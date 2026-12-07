package rules

import (
	"math/rand"

	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func IsCrossCollisionBlock(b registry.Block) bool { return b.IsCrossCollision() }

func IsWallBlock(b registry.Block) bool { return b.IsWall() }

func IsStairsBlock(b registry.Block) bool { return b.IsStairs() }

func IsFenceGateBlock(b registry.Block) bool { return b.IsFenceGate() }

func IsFenceBlock(b registry.Block) bool { return b.IsFence() }

type ShapeWorld interface {
	BlockAt(x, y, z int32) uint16
	SetBlock(x, y, z int32, state uint16) bool
}

func NeighborShapedState(w BlockReader, rng *rand.Rand, state uint16, x, y, z int32) uint16 {
	b := registry.BlockOf(state)
	switch {
	case b == registry.BlockRedstoneWire:
		if !wireHasFloor(w, x, y, z) {
			return state
		}
		if s, ok := WireStateFromState(w, state, x, y, z); ok {
			return s
		}
	case b == registry.BlockTripwire:

		if s, ok := TripwireStateFromState(w, state, x, y, z); ok {
			return s
		}
	case b.IsCrossCollision():
		return CrossStateFromState(w, b, state, x, y, z)
	case b.IsWall():
		return WallStateFromState(w, b, state, x, y, z)
	case b.IsStairs():
		return StairsStateWithShape(w, b, state, x, y, z)
	case b.IsFenceGate():
		return FenceGateStateInWall(w, b, state, x, y, z)
	case b == registry.BlockNoteBlock:

		if registry.StateValue(state, registry.PropInstrument) == "harp" {
			return NoteBlockInstrumentState(w, state, x, y, z)
		}
	case b == registry.BlockFire:
		return fireNeighborShapedState(w, state, x, y, z)
	}
	shaped := world.PlacementShape(w, rng, state, x, y, z)

	if !world.IsKnownAirState(shaped) {
		return shaped
	}
	return state
}

func wireHasFloor(w BlockReader, x, y, z int32) bool {
	below := w.BlockAt(x, y-1, z)
	if sw, ok := w.(interface {
		SupportState(x, y, z int32, state uint16) uint16
	}); ok {
		below = sw.SupportState(x, y-1, z, below)
	}
	return blocklogic.WireCanSupport(below)
}

func WithDefinedProperties(state uint16, defined map[string]string) uint16 {
	if len(defined) == 0 {
		return state
	}
	if int(state) >= registry.StateCount {
		return state
	}
	out := state
	for key, value := range defined {
		prop, ok := registry.PropNamed(key)
		if !ok {
			return registry.BlockOf(state).DefaultState()
		}

		if registry.StateValue(out, prop) == "" {
			continue
		}
		out, ok = registry.WithProp(out, prop, value)
		if !ok {
			return registry.BlockOf(state).DefaultState()
		}
	}
	return out
}

func ReconnectShapes(w ShapeWorld, x, y, z int32) []world.BlockChange {
	var out []world.BlockChange
	out = reconnectCross(w, out, x, y, z)
	out = reconnectWall(w, out, x, y, z, allSides)
	out = reconnectStairs(w, out, x, y, z)
	out = reconnectGate(w, out, x, y, z)
	for _, ch := range out[:len(out):len(out)] {
		out = updateNeighborShapes(w, ch.X, ch.Y, ch.Z, shapeUpdateLimit-1, out)
	}
	return updateNeighborShapes(w, x, y, z, shapeUpdateLimit, out)
}

var neighborSides = [4]struct {
	dx, dz int32
	facing string
}{{0, -1, "south"}, {0, 1, "north"}, {1, 0, "west"}, {-1, 0, "east"}}

const shapeUpdateLimit = 511

func UpdateNeighborShapes(w ShapeWorld, x, y, z int32) []world.BlockChange {
	return updateNeighborShapes(w, x, y, z, shapeUpdateLimit, nil)
}

func updateNeighborShapes(w ShapeWorld, x, y, z int32, limit int, out []world.BlockChange) []world.BlockChange {
	if limit <= 0 {
		return out
	}

	for _, d := range neighborSides {
		from := len(out)
		out = reconnectCrossSide(w, out, x+d.dx, y, z+d.dz, d.facing)
		out = cascadeShapes(w, out, from, limit)
	}

	for _, d := range neighborSides {
		from := len(out)
		out = reconnectWall(w, out, x+d.dx, y, z+d.dz, d.facing)
		out = cascadeShapes(w, out, from, limit)
	}
	from := len(out)
	out = reconnectWall(w, out, x, y-1, z, "")
	out = cascadeShapes(w, out, from, limit)

	for _, d := range neighborSides {
		from := len(out)
		out = reconnectStairs(w, out, x+d.dx, y, z+d.dz)
		out = cascadeShapes(w, out, from, limit)
	}

	for _, d := range neighborSides {
		from := len(out)
		out = reconnectGate(w, out, x+d.dx, y, z+d.dz)
		out = cascadeShapes(w, out, from, limit)
	}
	from = len(out)
	out = reconnectPlantHeads(w, out, x, y, z)
	out = cascadeShapes(w, out, from, limit)

	for _, d := range [6][3]int32{{0, -1, 0}, {0, 1, 0}, {1, 0, 0}, {-1, 0, 0}, {0, 0, 1}, {0, 0, -1}} {
		from := len(out)
		out = reconnectMossyCarpet(w, out, x+d[0], y+d[1], z+d[2])
		out = cascadeShapes(w, out, from, limit)
	}
	return out
}

func cascadeShapes(w ShapeWorld, out []world.BlockChange, from, limit int) []world.BlockChange {
	for i, to := from, len(out); i < to; i++ {
		ch := out[i]
		out = updateNeighborShapes(w, ch.X, ch.Y, ch.Z, limit-1, out)
	}
	return out
}

func reconnectGate(w ShapeWorld, out []world.BlockChange, x, y, z int32) []world.BlockChange {
	state := w.BlockAt(x, y, z)
	b := registry.BlockOf(state)
	if !b.IsFenceGate() {
		return out
	}
	newState := FenceGateStateInWall(w, b, state, x, y, z)
	if newState == state || !w.SetBlock(x, y, z, newState) {
		return out
	}
	return append(out, world.BlockChange{X: x, Y: y, Z: z, State: newState})
}

func reconnectStairs(w ShapeWorld, out []world.BlockChange, x, y, z int32) []world.BlockChange {
	state := w.BlockAt(x, y, z)
	b := registry.BlockOf(state)
	if !b.IsStairs() {
		return out
	}
	newState := StairsStateWithShape(w, b, state, x, y, z)
	if newState == state || !w.SetBlock(x, y, z, newState) {
		return out
	}
	return append(out, world.BlockChange{X: x, Y: y, Z: z, State: newState})
}

const allSides = "all"

func reconnectWall(w ShapeWorld, out []world.BlockChange, x, y, z int32, facing string) []world.BlockChange {
	state := w.BlockAt(x, y, z)
	b := registry.BlockOf(state)
	if !b.IsWall() {
		return out
	}
	newState := WallStateForNeighbor(w, b, state, x, y, z, facing)
	if newState == state || !w.SetBlock(x, y, z, newState) {
		return out
	}
	out = append(out, world.BlockChange{X: x, Y: y, Z: z, State: newState})
	return reconnectWall(w, out, x, y-1, z, "")
}

func reconnectCrossSide(w ShapeWorld, out []world.BlockChange, x, y, z int32, facing string) []world.BlockChange {
	state := w.BlockAt(x, y, z)
	b := registry.BlockOf(state)
	if !b.IsCrossCollision() {
		return out
	}
	prop := sidePropOf(facing)
	want := CrossConnects(w, b, x, y, z, facing)
	if registry.StateBool(state, prop) == want {
		return out
	}
	newState, ok := registry.WithBool(state, prop, want)
	if !ok || newState == state || !w.SetBlock(x, y, z, newState) {
		return out
	}
	return append(out, world.BlockChange{X: x, Y: y, Z: z, State: newState})
}

func reconnectCross(w ShapeWorld, out []world.BlockChange, x, y, z int32) []world.BlockChange {
	state := w.BlockAt(x, y, z)
	b := registry.BlockOf(state)
	if !b.IsCrossCollision() {
		return out
	}
	newState := CrossStateFromState(w, b, state, x, y, z)
	if newState == state || !w.SetBlock(x, y, z, newState) {
		return out
	}
	return append(out, world.BlockChange{X: x, Y: y, Z: z, State: newState})
}
