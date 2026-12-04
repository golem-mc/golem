package entity

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
)

func TestOverlapsSolid(t *testing.T) {
	level := world.NewDimensionWorld(t.TempDir(), true, world.NewFlatGenerator())
	defer level.Close()
	pos := world.ChunkPos{}
	level.Acquire(pos)
	defer level.Release(pos)
	stone := defaultState(t, "minecraft:stone")
	level.SetBlock(5, 64, 5, stone)
	level.SetBlock(6, 64, 5, defaultState(t, "minecraft:oak_fence"))
	level.SetBlock(12, 66, 12, stone)
	w := Bodies{World: level, Boxes: []AABB{{13, 65, 13, 14, 66, 14}}}

	for _, tc := range []struct {
		name string
		box  AABB
		want bool
	}{
		{"touching_stone", AABB{5.375, 65, 5.375, 5.625, 65.25, 5.625}, false},
		{"inside_stone", AABB{5.375, 64.875, 5.375, 5.625, 65.125, 5.625}, true},
		{"touching_fence", AABB{6.625, 65, 5.375, 6.875, 65.25, 5.625}, false},
		{"inside_fence_above_base", AABB{6.375, 65, 5.375, 6.625, 65.25, 5.625}, true},
		{"inside_body", AABB{13.375, 65, 13.375, 13.625, 65.25, 13.625}, true},
		{"large_box", AABB{8.125, 65.125, 8.125, 12.875, 66.875, 12.875}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := overlapsSolid(w, noCtx, tc.box); got != tc.want {
				t.Errorf("overlapsSolid = %v, want %v", got, tc.want)
			}
		})
	}
}
