package rules

import "github.com/golem-mc/golem/registry"

func StairsStateForPlacement(w BlockReader, b registry.Block, placed uint16, x, y, z int32) uint16 {
	if !b.IsStairs() {
		return placed
	}
	placed, _ = registry.WithBool(placed, registry.PropWaterlogged, waterAt(w, x, y, z))
	return StairsStateWithShape(w, b, placed, x, y, z)
}

func StairsStateWithShape(w BlockReader, b registry.Block, placed uint16, x, y, z int32) uint16 {
	return registry.StairsStateWithShape(w, b, placed, x, y, z)
}
