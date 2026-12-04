package entity

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/rules"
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
	w.SetBlock(12, 79, 8, registry.BlockDirtPath.DefaultState())
	w.SetBlock(13, 78, 8, registry.BlockBlueIce.DefaultState())

	const ice = float64(float32(0.989))
	const stone = float64(float32(0.6))
	for _, tc := range []struct {
		name string
		want float64
		f    func() float64
	}{
		{"item_center", ice, func() float64 { return groundFrictionBelow(w, 8.5, 80, 8.5, 0.125) }},
		{"mob_center", ice, func() float64 { return groundFrictionBelow(w, 8.5, 80, 8.5, 0.3) }},
		{"item_edge", ice, func() float64 { return groundFrictionBelow(w, 9.05, 80, 8.5, 0.125) }},
		{"item_moved_center", ice, func() float64 {
			return itemFrictionBelow(w, 8.5, 80, 8.5, rules.Support{X: 8, Y: 79, Z: 8, Found: true})
		}},
		{"item_moved_path_edge", stone, func() float64 {
			return itemFrictionBelow(w, 13.35, 79.9375, 8.5, rules.Support{X: 12, Y: 79, Z: 8, Found: true})
		}},
		{"item_support_path_edge", stone, func() float64 {
			sup, _ := rules.SupportMoved(w, 13.35, 79.9375, 8.5, 0.125, 0.5, 0, false)
			return itemFrictionBelow(w, 13.35, 79.9375, 8.5, sup)
		}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			if got := tc.f(); got != tc.want {
				b.Fatalf("friction = %v, want %v", got, tc.want)
			}
			b.ReportAllocs()
			for b.Loop() {
				tc.f()
			}
		})
	}
}
