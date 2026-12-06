package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/registry"
)

func BenchmarkAllaysHearNote(b *testing.B) {
	for _, tc := range []struct {
		name  string
		block registry.Block
		cows  int
	}{{"glass", registry.BlockGlass, 0}, {"wool", registry.BlockWhiteWool, 0}, {"glassFarCows", registry.BlockGlass, 2000}} {
		b.Run(tc.name, func(b *testing.B) {
			s, w := newCommandBenchServer(b, 0)
			for y := int32(64); y < 70; y++ {
				for z := range int32(8) {
					w.SetBlock(2, y, z, tc.block.DefaultState())
				}
			}
			for i := range 16 {
				s.spawnMobInDim(s.allDims()[0], entity.TypeAllay, 4.5+float64(i%4), 65, 0.5+float64(i/4), int64(i), nil)
			}
			for i := range tc.cows {
				s.spawnMobInDim(s.allDims()[0], entity.TypeCow, 60.5+float64(i%64), 65, 60.5+float64(i/64%64), int64(i), nil)
			}
			b.ReportAllocs()
			for b.Loop() {
				s.allaysHearNote(w, 0, 64, 0)
			}
		})
	}
}
