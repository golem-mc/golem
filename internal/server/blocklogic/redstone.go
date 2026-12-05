package blocklogic

import (
	"strconv"

	"github.com/golem-mc/golem/registry"
)

type BlockReader interface {
	BlockAt(x, y, z int32) uint16
}

type WireReader interface {
	BlockReader
	ConductorAt(x, y, z int32) bool
	SupportState(x, y, z int32, state uint16) uint16
}

var wireFaces = [4]int{2, 3, 5, 4}
var wireOffsets = [6][2]int32{2: {0, -1}, 3: {0, 1}, 4: {-1, 0}, 5: {1, 0}}

func wireConnectingSide(w WireReader, x, y, z int32, face int, canConnectUp bool) int {
	off := wireOffsets[face]
	nx, nz := x+off[0], z+off[1]
	side := w.BlockAt(nx, y, nz)
	if canConnectUp {
		block := registry.BlockOf(side)
		support := side
		if block == registry.BlockMovingPiston {
			support = w.SupportState(nx, y, nz, side)
		}
		if (block.InGroup(registry.GroupTrapdoor) || WireCanSupport(support)) &&
			WireConnectsTo(w.BlockAt(nx, y+1, nz), 0, false) {
			if registry.FaceSturdy(support, Opposite(face), registry.SupportFull) {
				return 2
			}
			return 1
		}
	}
	if WireConnectsTo(side, face, true) ||
		!w.ConductorAt(nx, y, nz) && WireConnectsTo(w.BlockAt(nx, y-1, nz), 0, false) {
		return 1
	}
	return 0
}

func WireSides(state uint16) [4]int {
	var sides [4]int
	for i := range sides {
		sides[i] = int(registry.StateWireSide(state, i))
	}
	return sides
}

func WireShape(w WireReader, x, y, z int32, wasDot bool) [4]int {
	canConnectUp := !w.ConductorAt(x, y+1, z)
	var sides [4]int
	for i, face := range wireFaces {
		sides[i] = wireConnectingSide(w, x, y, z, face, canConnectUp)
	}
	if wasDot && sides == [4]int{} {
		return sides
	}
	return WireIsolatedPair(sides)
}

func WireShapeUpdate(w WireReader, x, y, z int32, sides [4]int, face int) [4]int {
	if face != 1 {
		index := WireSideIndex(face)
		side := wireConnectingSide(w, x, y, z, face, !w.ConductorAt(x, y+1, z))
		cross := sides[0] != 0 && sides[1] != 0 && sides[2] != 0 && sides[3] != 0
		if (side != 0) == (sides[index] != 0) && !cross {
			sides[index] = side
			return sides
		}
	}
	return WireShape(w, x, y, z, sides == [4]int{})
}

func WireCanSupport(state uint16) bool {
	return registry.FaceSturdy(state, 1, registry.SupportFull) || registry.BlockOf(state) == registry.BlockHopper
}

func WireConnectsTo(state uint16, face int, withFace bool) bool {
	switch registry.BlockOf(state) {
	case registry.BlockRedstoneWire:
		return true
	case registry.BlockRepeater:
		facing := registry.StateFacing(state)
		return withFace && (face == facing || face == Opposite(facing))
	case registry.BlockObserver:
		return withFace && face == registry.StateFacing(state)
	}
	return withFace && registry.IsRedstoneSignalSourceState(state)
}

func WireIsolatedPair(conns [4]int) [4]int {
	n, s, e, ww := conns[0], conns[1], conns[2], conns[3]
	nsEmpty := n == 0 && s == 0
	ewEmpty := e == 0 && ww == 0
	if ww == 0 && nsEmpty {
		ww = 1
	}
	if e == 0 && nsEmpty {
		e = 1
	}
	if n == 0 && ewEmpty {
		n = 1
	}
	if s == 0 && ewEmpty {
		s = 1
	}
	return [4]int{n, s, e, ww}
}

var wireSideNames = [3]string{"none", "side", "up"}

var wireStates = func() [16][3][3][3][3]uint16 {
	var t [16][3][3][3][3]uint16
	for p := range 16 {
		for e := range 3 {
			for n := range 3 {
				for s := range 3 {
					for w := range 3 {
						id, ok := registry.FindState("minecraft:redstone_wire", map[string]string{
							"power": strconv.Itoa(p),
							"east":  wireSideNames[e],
							"north": wireSideNames[n],
							"south": wireSideNames[s],
							"west":  wireSideNames[w],
						})
						if ok {
							t[p][e][n][s][w] = id
						}
					}
				}
			}
		}
	}
	return t
}()

func WireState(power, east, north, south, west int) uint16 {
	return wireStates[power][east][north][south][west]
}

func TripwireConnects(state uint16, d int) bool {
	switch registry.BlockOf(state) {
	case registry.BlockTripwire:
		return true
	case registry.BlockTripwireHook:
		return registry.StateFacing(state) == Opposite(d)
	}
	return false
}
