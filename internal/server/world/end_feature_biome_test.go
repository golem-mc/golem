package world

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/internal/server/world/terrain"
)

func TestEndFeatureBiome(t *testing.T) {
	g := NewEndGenerator(5)
	for _, tt := range []struct {
		name string
		x, z int32
	}{
		{"before positive chunk edge", 1599, 1600},
		{"on positive chunk edge", 1600, 1600},
		{"before negative chunk edge", -1601, -1600},
		{"on negative chunk edge", -1600, -1600},
		// Zooming at these edges can cross the 64-chunk radius as Y changes.
		{"east island boundary", 1040, 8},
		{"west island boundary", -1024, 8},
		{"south island boundary", 8, 1040},
		{"north island boundary", 8, -1024},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, y := range []int32{0, 45, 64, 108, 255} {
				qx, qy, qz := levelgen.ZoomedQuart(g.zoomSeed, tt.x, y, tt.z)
				want := terrain.EndBiomeAt(g.state.Router.Erosion, qx, qy, qz)
				if got := g.featureBiome(tt.x, y, tt.z); got != want {
					t.Errorf("featureBiome(%d, %d, %d) = %v, want %v at quart (%d, %d, %d)",
						tt.x, y, tt.z, got, want, qx, qy, qz)
				}
			}
		})
	}

	t.Run("warm lookup allocations", func(t *testing.T) {
		// AllocsPerRun warms the lookup before measuring.
		if got := testing.AllocsPerRun(100, func() { g.featureBiome(1608, 64, 1608) }); got != 0 {
			t.Errorf("warm featureBiome allocations = %g, want 0", got)
		}
	})
}
