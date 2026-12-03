package entity

import (
	"testing"

	"github.com/golem-mc/golem/registry"
)

func BenchmarkMobDaylightBurn(b *testing.B) {
	for _, tc := range []struct {
		name  string
		block registry.Block
	}{
		{"Dry", registry.BlockAir},
		{"Water", registry.BlockWater},
	} {
		b.Run(tc.name, func(b *testing.B) {
			w := newTestWorld()
			w.burn, w.sky, w.darken = true, 15, 0
			w.set(0, 64, 0, tc.block.DefaultState())
			z := hunter()
			z.updateMobFluids(&w)
			var scan contactScan
			b.ReportAllocs()
			for b.Loop() {
				z.burnStep(&w, &scan, nil)
			}
		})
	}
}
