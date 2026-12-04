package entity

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func BenchmarkGroundFrictionBelow(b *testing.B) {
	w := world.NewDimensionWorld(b.TempDir(), true, world.NewFlatGenerator())
	defer w.Close()
	pos := world.ChunkPos{}
	w.Acquire(pos)
	defer w.Release(pos)
	w.SetBlock(8, 79, 8, registry.BlockBlueIce.DefaultState())
	w.SetBlock(9, 79, 8, registry.BlockAir.DefaultState())

	for _, tc := range []struct {
		name         string
		x, halfWidth float64
	}{
		{"item_center", 8.5, 0.125},
		{"mob_center", 8.5, 0.3},
		{"item_edge", 9.05, 0.125},
	} {
		b.Run(tc.name, func(b *testing.B) {
			const want = float64(float32(0.989))
			if got := groundFrictionBelow(w, tc.x, 80, 8.5, tc.halfWidth, 0.500001); got != want {
				b.Fatalf("friction = %v, want %v", got, want)
			}
			b.ReportAllocs()
			for b.Loop() {
				groundFrictionBelow(w, tc.x, 80, 8.5, tc.halfWidth, 0.500001)
			}
		})
	}
}
