package rules

import "github.com/golem-mc/golem/registry"

func CrossConnections(w BlockReader, b registry.Block, x, y, z int32) (north, south, east, west bool) {
	north = CrossConnects(w, b, x, y, z, "north")
	south = CrossConnects(w, b, x, y, z, "south")
	east = CrossConnects(w, b, x, y, z, "east")
	west = CrossConnects(w, b, x, y, z, "west")
	return north, south, east, west
}

func CrossConnects(w BlockReader, b registry.Block, x, y, z int32, dir string) bool {
	dx, dz := registry.SideOffset(dir)
	state := w.BlockAt(x+dx, y, z+dz)
	return registry.ConnectsToCross(b, state, dir)
}

func sidePropOf(dir string) registry.Prop {
	switch dir {
	case "north":
		return registry.PropNorth
	case "south":
		return registry.PropSouth
	case "east":
		return registry.PropEast
	}
	return registry.PropWest
}

func CrossStateWithConnections(w BlockReader, b registry.Block, x, y, z int32) uint16 {
	return CrossStateFromState(w, b, b.DefaultState(), x, y, z)
}

func CrossStateFromState(w BlockReader, b registry.Block, base uint16, x, y, z int32) uint16 {
	north, south, east, west := CrossConnections(w, b, x, y, z)
	if registry.BlockOf(base) == b && registry.StateBool(base, registry.PropNorth) == north &&
		registry.StateBool(base, registry.PropSouth) == south &&
		registry.StateBool(base, registry.PropEast) == east &&
		registry.StateBool(base, registry.PropWest) == west {
		return base
	}
	base, _ = registry.WithBool(base, registry.PropNorth, north)
	base, _ = registry.WithBool(base, registry.PropSouth, south)
	base, _ = registry.WithBool(base, registry.PropEast, east)
	base, _ = registry.WithBool(base, registry.PropWest, west)
	return base
}
