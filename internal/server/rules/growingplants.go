package rules

import (
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const maxPlantHeadAge = 25

func GrowingPlantPlacementState(w BlockReader, state uint16, x, y, z int32, randomAge func(int) int) uint16 {
	head := registry.BlockOf(state)
	body, dy, ok := world.GrowingPlantHead(head)
	if !ok {
		return state
	}
	if isPlantOf(w.BlockAt(x, y+dy, z), head, body) {
		return body.DefaultState()
	}
	if s, ok := registry.WithInt(head.DefaultState(), registry.PropAge, randomAge(maxPlantHeadAge)); ok {
		return s
	}
	return state
}

var plantHeadBlocks = registry.BlocksOf(func(b registry.Block) bool {
	_, _, ok := world.GrowingPlantHead(b)
	return ok
})

func isPlantOf(state uint16, head, body registry.Block) bool {
	b := registry.BlockOf(state)
	return b == head || b == body
}

func reconnectPlantHeads(w ShapeWorld, out []world.BlockChange, x, y, z int32) []world.BlockChange {
	if !world.IsGrowingPlantState(w.BlockAt(x, y, z)) {
		return out
	}
	for _, dy := range [2]int32{-1, 1} {
		state := w.BlockAt(x, y+dy, z)
		head := registry.BlockOf(state)
		if !plantHeadBlocks[head] {
			continue
		}
		bodyBlock, growth, _ := world.GrowingPlantHead(head)
		if growth != -dy || !isPlantOf(w.BlockAt(x, y, z), head, bodyBlock) {
			continue
		}
		body := world.GrowingPlantHeadShape(state, w.BlockAt(x, y, z))
		if !w.SetBlock(x, y+dy, z, body) {
			continue
		}
		out = append(out, world.BlockChange{X: x, Y: y + dy, Z: z, State: body})
	}
	return out
}

func MangrovePropaguleItemState(state uint16) uint16 {
	if registry.BlockOf(state) != registry.BlockMangrovePropagule {
		return state
	}
	if s, ok := registry.WithInt(state, registry.PropAge, 4); ok {
		return s
	}
	return state
}
