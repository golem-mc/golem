package rules

import "github.com/golem-mc/golem/registry"

func WallConnections(w BlockReader, x, y, z int32) (north, south, east, west bool) {
	return registry.WallConnections(w, x, y, z)
}

func WallStateWithConnections(w BlockReader, b registry.Block, x, y, z int32) uint16 {
	return registry.WallStateWithConnections(w, b, x, y, z)
}

func WallStateFromState(w BlockReader, b registry.Block, base uint16, x, y, z int32) uint16 {
	return registry.WallStateFromState(w, b, base, x, y, z)
}

func WallStateForNeighbor(w BlockReader, b registry.Block, base uint16, x, y, z int32, facing string) uint16 {
	return registry.WallStateForNeighbor(w, b, base, x, y, z, facing)
}

func WallStateFromConnections(b registry.Block, north, south, east, west bool, above uint16) uint16 {
	return registry.WallStateFromConnections(b, north, south, east, west, above)
}
