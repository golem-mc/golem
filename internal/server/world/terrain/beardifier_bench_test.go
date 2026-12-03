package terrain

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
)

func BenchmarkBeardJunctionVolume(b *testing.B) {
	junctions := make([]levelgen.BeardJunction, 16)
	for i := range junctions {
		junctions[i] = levelgen.BeardJunction{X: (i % 4) * 4, GroundY: 64 + i%3, Z: (i / 4) * 4}
	}
	c := NewContext(NewBeardifier(nil, junctions))
	v := NewVolume(16, 32, 16, 0, 48, 0)
	out := make([]float32, 16*32*16)
	s := BeardifierSampler()
	b.ReportAllocs()
	for b.Loop() {
		s.SampleVolume(c, out, v)
	}
	if out[v.Index(8, 16, 8)] == 0 {
		b.Fatal("center sample is zero")
	}
}

func BenchmarkBeardifierVolume(b *testing.B) {
	// Nearby rooms and junctions feed one chunk's full-height density volume.
	rigids := make([]levelgen.BeardRigid, 16)
	junctions := make([]levelgen.BeardJunction, len(rigids))
	for i := range rigids {
		x, y, z := (i%4)*8-8, -42+(i%3)*3, (i/4)*8-8
		rigids[i] = levelgen.BeardRigid{
			Box:        levelgen.BoundingBox{MinX: x, MinY: y, MinZ: z, MaxX: x + 7, MaxY: y + 6, MaxZ: z + 7},
			Adjustment: levelgen.AdjustBeardBox, GroundLevelDelta: 1,
		}
		junctions[i] = levelgen.BeardJunction{X: x + 4, GroundY: y + 1, Z: z}
	}
	c := NewContext(NewBeardifier(rigids, junctions))
	v := NewVolume(16, 384, 16, 0, -64, 0)
	out := make([]float32, v.Size())
	s := BeardifierSampler()
	b.ReportAllocs()
	for b.Loop() {
		s.SampleVolume(c, out, v)
	}
	if out[v.Index(8, 24, 8)] == 0 {
		b.Fatal("center sample is zero")
	}
}
