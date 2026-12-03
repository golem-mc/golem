package world

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/registry"
)

func BenchmarkPlaceOreAboveTerrain(b *testing.B) {
	g := NewOverworldGenerator(5)
	place := compileConfigured("minecraft:ore_iron")
	probeRegion := func() {
		r := newDecorRegion(g, newChunk(0, 0), worldMinY, worldHeight)
		for i := range int32(100) {
			place(r, [3]int32{i % 16, 300, i / 16})
		}
	}
	probeRegion()
	b.ReportAllocs()
	for b.Loop() {
		probeRegion()
	}
}

// BenchmarkPlaceOreVeins runs coal veins below and along a stone surface.
func BenchmarkPlaceOreVeins(b *testing.B) {
	src := newGoldenTerrain()
	center := newChunk(0, 0)
	center.Fill(worldMinY, 48, registry.BlockStone.DefaultState())
	snapshot := &shapedTerrain{}
	snapshot.keep(center, false)
	place := compileConfigured("minecraft:ore_coal")
	b.ReportAllocs()
	for b.Loop() {
		r := &decorRegion{src: src, center: center, minY: worldMinY, height: worldHeight, rng: levelgen.NewWorldgenRandom(0)}
		slot := r.slot(0, 0)
		r.near[slot], r.protos[slot] = snapshot, &decorProto{}
		for i := range int32(60) {
			place(r, [3]int32{5 + i%6, 44 + i%5, 5 + i/10})
		}
	}
}

func BenchmarkTerrainBuildSnapshot(b *testing.B) {
	g := NewOverworldGenerator(5)
	c := newChunk(0, 0)
	g.shapeTerrain(c)
	b.ReportAllocs()
	for b.Loop() {
		var s shapedTerrain
		s.keep(c, true)
	}
}
