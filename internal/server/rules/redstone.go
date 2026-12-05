package rules

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

type wireReader struct{ BlockReader }

func (w wireReader) ConductorAt(x, y, z int32) bool {
	return registry.IsRedstoneConductorState(w.BlockAt(x, y, z))
}

func (w wireReader) SupportState(_, _, _ int32, state uint16) uint16 { return state }

func wireReadView(w BlockReader) blocklogic.WireReader {
	if live, ok := w.(blocklogic.WireReader); ok {
		return live
	}
	return wireReader{w}
}

func WirePlacementState(w BlockReader, x, y, z int32) (uint16, bool) {
	if !blocklogic.WireCanSupport(w.BlockAt(x, y-1, z)) {
		return 0, false
	}
	sides := blocklogic.WireShape(wireReadView(w), x, y, z, false)
	return blocklogic.WireState(0, sides[2], sides[0], sides[1], sides[3]), true
}

func WireStateFromState(w BlockReader, base uint16, x, y, z int32) (uint16, bool) {
	if registry.BlockOf(base) != registry.BlockRedstoneWire {
		return 0, false
	}
	view := wireReadView(w)
	sides := blocklogic.WireSides(base)
	for _, d := range [5]int{dirWest, dirEast, dirNorth, dirSouth, dirUp} {
		sides = blocklogic.WireShapeUpdate(view, x, y, z, sides, d)
	}
	return blocklogic.WireState(registry.StatePower(base), sides[2], sides[0], sides[1], sides[3]), true
}

const (
	dirDown  = 0
	dirUp    = 1
	dirNorth = 2
	dirSouth = 3
	dirWest  = 4
	dirEast  = 5
)

var dirDeltas = [6][3]int32{
	{0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0},
}

func TripwirePlacementState(w BlockReader, x, y, z int32) (uint16, bool) {
	return tripwireConnected(w, x, y, z, registry.BlockTripwire.DefaultState())
}

func TripwireStateFromState(w BlockReader, base uint16, x, y, z int32) (uint16, bool) {
	if registry.BlockOf(base) != registry.BlockTripwire {
		return 0, false
	}
	return tripwireConnected(w, x, y, z, base)
}

func tripwireConnected(w BlockReader, x, y, z int32, base uint16) (uint16, bool) {
	sides := [...]struct {
		dir  int
		prop registry.Prop
	}{{dirNorth, registry.PropNorth}, {dirSouth, registry.PropSouth}, {dirEast, registry.PropEast}, {dirWest, registry.PropWest}}
	ok := true
	for _, s := range sides {
		var set bool
		base, set = registry.WithBool(base, s.prop, blocklogic.TripwireConnects(w.BlockAt(x+dirDeltas[s.dir][0], y, z+dirDeltas[s.dir][1]), s.dir))
		ok = ok && set
	}
	return base, ok
}

const (
	targetHitPowerMax = 15.0
	targetHitPowerMin = 1
)

func TargetHitPower(face int32, x, y, z float64) int {
	fracX := math.Abs(x - math.Floor(x) - 0.5)
	fracY := math.Abs(y - math.Floor(y) - 0.5)
	fracZ := math.Abs(z - math.Floor(z) - 0.5)
	var off float64
	switch face {
	case protocol.FaceBottom, protocol.FaceTop:
		off = math.Max(fracX, fracZ)
	case protocol.FaceNorth, protocol.FaceSouth:
		off = math.Max(fracX, fracY)
	default:
		off = math.Max(fracY, fracZ)
	}
	closeness := (0.5 - off) / 0.5
	power := targetHitPowerMax * math.Max(0, math.Min(1, closeness))
	return max(targetHitPowerMin, int(math.Ceil(power)))
}

const (
	TargetHoldTicksArrow = 20
	TargetHoldTicksOther = 8
)

func TargetHoldTicks(arrow bool) int {
	if arrow {
		return TargetHoldTicksArrow
	}
	return TargetHoldTicksOther
}

func IsTargetBlock(state uint16) bool {
	return registry.BlockOf(state) == registry.BlockTarget
}
