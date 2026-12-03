package world

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world/terrain"
	"github.com/golem-mc/golem/registry"
)

func TestAssignOverworldBiomes(t *testing.T) {
	g := &OverworldGenerator{}
	desert := int32(registry.BiomeDesert)
	g.biomeIDs[terrain.OverworldDesert] = desert
	g.biomeIDs[terrain.OverworldForest] = desert
	g.biomeIDs[terrain.OverworldPlains] = plainsBiome
	var uniformGrid biomeGrid
	for x := range uniformGrid {
		for y := range uniformGrid[x] {
			for z := range uniformGrid[x][y] {
				uniformGrid[x][y][z] = terrain.OverworldDesert
			}
		}
	}
	// Distinct source indices can name the same registry biome.
	uniformGrid[2][37][0] = terrain.OverworldForest

	for _, tc := range []struct {
		name   string
		plains [][3]int // one cell in each mixed section
	}{
		{name: "uniform"},
		{name: "mixed", plains: [][3]int{{1, 37, 2}, {2, 95, 1}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			grid := uniformGrid
			for _, p := range tc.plains {
				grid[p[0]][p[1]][p[2]] = terrain.OverworldPlains
			}
			c := newChunk(0, 0)
			cached := &biomeSnapshot{uniform: plainsBiome}
			for i := range c.sections {
				c.sections[i].biomeGrid.Store(cached)
			}
			g.assignBiomes(c, &grid)
			for x := range grid {
				for y := range grid[x] {
					for z, b := range grid[x][y] {
						want := g.biomeIDs[b]
						if got := c.BiomeAt(int32(x)*4, worldMinY+int32(y)*4, int32(z)*4); got != want {
							t.Fatalf("cell (%d, %d, %d): biome %d, want %d", x, y, z, got, want)
						}
					}
				}
			}
			if got := c.BiomeAt(0, worldMinY-1, 0); got != plainsBiome {
				t.Errorf("out-of-range biome %d, want %d", got, plainsBiome)
			}
			for i := range c.sections {
				if c.sections[i].biomeGrid.Load() != nil {
					t.Errorf("section %d retained its biome snapshot", i)
				}
			}
			allocs := testing.AllocsPerRun(10, func() {
				c.SetBiome(plainsBiome)
				g.assignBiomes(c, &grid)
			})
			if allocs != float64(len(tc.plains)) {
				t.Errorf("%g allocations, want one per mixed section (%d)", allocs, len(tc.plains))
			}
		})
	}
}
