package world

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/internal/server/world/terrain"
)

var netherQuartSink netherQuarts

func TestNetherQuartBiomes(t *testing.T) {
	g := NewNetherGenerator(5)
	for _, c := range [][2]int32{{0, 0}, {-1, -1}, {-17, 23}, {100, 100}, {-300, 5}} {
		q := g.quartBiomes(c[0], c[1])
		last := levelgen.NetherWastes
		for i := range q {
			for j := range q[i] {
				want := terrain.NetherBiomeAt(g.state.Router, c[0]*4-1+int32(i), 0, c[1]*4-1+int32(j), last)
				if q[i][j] != want {
					t.Fatalf("chunk %v cell %d,%d = %v, want %v", c, i, j, q[i][j], want)
				}
				last = q[i][j]
			}
		}
	}
}

func BenchmarkNetherQuartBiomes(b *testing.B) {
	g := NewNetherGenerator(5)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		netherQuartSink = g.quartBiomes(int32(100+i%16), 100)
	}
}
