package rules

import (
	"testing"

	"github.com/golem-mc/golem/registry"
)

// vanilla: ServerExplosion.getSeenPercent, SlabBlock.getShape, AABB.clipPoint
func TestExplosionExposureClipsCollisionShapes(t *testing.T) {
	slab := registry.BlockStoneSlab.DefaultState()
	wetSlab, ok := registry.WithBool(slab, registry.PropWaterlogged, true)
	if !ok {
		t.Fatal("could not waterlog the slab")
	}
	carpet := registry.BlockWhiteCarpet.DefaultState()
	ladder := registry.MustState("minecraft:ladder", map[string]string{"facing": "south"})
	for _, tc := range []struct {
		name      string
		state     uint16
		behind    uint16
		y, z, end float64
		want      float64
	}{
		{"above a bottom slab", slab, 0, 64.75, 0.5, 2.5, 1},
		{"through a bottom slab", slab, 0, 64.25, 0.5, 2.5, 0},
		{"slab face at endpoint", slab, 0, 64.25, 0.5, 1, 1},
		{"centre in the empty half of a slab cell", slab, 0, 64.75, 0.5, 1.5, 1},
		{"centre inside the slab", slab, 0, 64.25, 0.5, 1.5, 0},
		{"stone behind the slab", slab, registry.BlockStone.DefaultState(), 64.75, 0.5, 3.5, 0},
		{"above a waterlogged slab", wetSlab, 0, 64.75, 0.5, 2.5, 1},
		{"through a thin carpet", carpet, 0, 64.03, 0.5, 2.5, 0},
		{"above a thin carpet", carpet, 0, 64.1, 0.5, 2.5, 1},
		{"beside a ladder", ladder, 0, 64.5, 0.5, 2.5, 1},
		{"through a ladder", ladder, 0, 64.5, 0.1, 2.5, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := stubBlocks{{1, 64, 0}: tc.state, {2, 64, 0}: tc.behind}
			prefilled := NewPrefilledBlocks(raw, -1, 63, -1, 3, 65, 1)
			defer prefilled.Release()
			// A snapshot that begins at the slab also exercises the walk
			// used when an endpoint lies outside the prefilled box.
			narrow := NewPrefilledBlocks(raw, 1, 64, 0, 3, 64, 0)
			defer narrow.Release()
			for _, reader := range []struct {
				name string
				w    BlockReader
			}{
				{"generic", raw}, {"prefilled", prefilled}, {"outside snapshot", narrow},
			} {
				if got := ExplosionExposure(reader.w, 0.5, tc.y, tc.z, 0.5, tc.y, tc.z, tc.end, tc.y, tc.z); got != tc.want {
					t.Errorf("%s exposure = %v, want %v", reader.name, got, tc.want)
				}
			}
		})
	}
}
