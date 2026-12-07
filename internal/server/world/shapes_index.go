package world

import (
	"sync/atomic"

	"github.com/golem-mc/golem/registry"
)

var isShapeBlock = registry.BlocksOf(func(b registry.Block) bool {
	_, plant := growingPlants[b]
	return b.IsCrossCollision() || b.IsWall() || b.IsStairs() || b.IsFenceGate() || plant ||
		b == registry.BlockPaleMossCarpet
})

type shapeTagTable struct {
	tags     *registry.BlockTagLookup
	extended bool
}

var shapeTagCache atomic.Pointer[shapeTagTable]

func shapeTagsExtended() bool {
	tags := registry.CurrentBlockTags()
	t := shapeTagCache.Load()
	if t == nil || t.tags != tags {
		ids := [...]registry.BlockTagID{
			registry.TagIDWalls, registry.TagIDStairs, registry.TagIDFenceGates,
		}
		t = &shapeTagTable{tags: tags}
		for b := range registry.Block(registry.BlockCount) {
			if isShapeBlock[b] {
				continue
			}
			for _, id := range ids {
				if tags.InTag(b, id) {
					t.extended = true
				}
			}
		}
		shapeTagCache.Store(t)
	}
	return t.extended
}

func (w *World) ShapeBlocksIn(x0, y0, z0, x1, y1, z1 int32) bool {
	return shapeTagsExtended() || w.sectionCountIn(x0, y0, z0, x1, y1, z1, func(s *section) int32 { return s.shapes.Load() })
}
