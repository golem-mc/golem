package rules

import (
	"testing"

	"github.com/golem-mc/golem/registry"
)

func BenchmarkExplosionExposure(b *testing.B) {
	for _, obstructed := range []bool{false, true} {
		name := "OpenAirCrater"
		if obstructed {
			name = "PartiallyObstructed"
		}
		b.Run(name, func(b *testing.B) {
			stone := registry.BlockStone.DefaultState()
			blocks := stubBlocks{}
			for x := int32(-2); x <= 10; x++ {
				for z := int32(-2); z <= 6; z++ {
					blocks[[3]int32{x, 60, z}] = stone
				}
			}
			if obstructed {
				blocks[[3]int32{5, 64, 3}] = stone
			}
			p := NewPrefilledBlocks(blocks, -2, 60, -2, 10, 68, 6)
			defer p.Release()
			got := ExplosionExposure(p, 7.01, 64.6, 3.51, 7.99, 65.58, 4.49, 0.25, 64.75, 0.25)
			if !obstructed && got != 1 || obstructed && (got <= 0 || got >= 1) {
				b.Fatalf("fixture exposure = %v", got)
			}
			for b.Loop() {
				ExplosionExposure(p, 7.01, 64.6, 3.51, 7.99, 65.58, 4.49, 0.25, 64.75, 0.25)
			}
		})
	}
}
