package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/registry"
)

func BenchmarkShoveBodies(b *testing.B) {
	for _, tc := range []struct {
		name string
		far  int
	}{{"empty", 0}, {"farHerd", 2000}} {
		b.Run(tc.name, func(b *testing.B) {
			s, w := newCommandBenchServer(b, 0)
			dim := s.allDims()[0]
			stack := protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 1}
			for i := range tc.far {
				s.spawnMobInDim(dim, entity.TypeCow, 100.5+float64(i%64), 65, 100.5+float64(i/64%64), int64(i), nil)
				s.spawnItem(w, stack, 100.5+float64(i%64), 65, 100.5+float64(i/64%64), 0, 0, 0, 0)
			}
			sh := bodyShove{w: w, dy: 0.1, box: [6]float64{0, 64, 0, 1, 64.1, 1}, overlaps: slabOverlaps([6]float64{0, 64, 0, 1, 64.1, 1})}
			b.ReportAllocs()
			for b.Loop() {
				s.shoveBodiesBy(sh)
			}
		})
	}
}
