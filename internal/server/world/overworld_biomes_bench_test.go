package world

import "testing"

func BenchmarkAssignOverworldBiomes(b *testing.B) {
	g := NewOverworldGenerator(12345)
	positions := [...]ChunkPos{{0, 0}, {-3, 7}, {-90, -61}, {300, 41}}
	var grids [len(positions)]biomeGrid
	for i, pos := range positions {
		g.computeBiomes(pos.X, pos.Z, &grids[i])
	}
	c := newChunk(0, 0)
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		c.SetBiome(plainsBiome)
		g.assignBiomes(c, &grids[i])
		i = (i + 1) % len(grids)
	}
}

func BenchmarkFixedBiomeCellCache(b *testing.B) {
	g := NewFlatOverworldGeneratorFor(12345, "")
	var i int32
	var mask uint64
	b.ReportAllocs()
	for b.Loop() {
		mask |= g.biomeCellsOf(i, 0).mask
		i++
	}
	if mask != 1 {
		b.Fatalf("flat biome mask = %#x, want 1", mask)
	}
}
