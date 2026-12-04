package terrain

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
)

func newEndIslandsForTest(seed int64) Sampler {
	return EndOuterIslands(levelgen.NewLegacyRandom(seed))
}

func TestEndOuterIslandVolume(t *testing.T) {
	origins := [][2]int32{
		{1600, 1600}, {1616, 1600}, {-12, -12}, {-4, 4}, {-9, 7}, {0, 0}, {-1, 1},
		{1024, -1030}, {-1030, 1024}, {-1040, -1040}, {1015, 1017}, {123456, -98765}, {-5000000, 5000000},
		// grids straddling the central-exclusion fast path
		{-512, -16}, {496, -16}, {-16, -512}, {-16, 496}, {-400, -400}, {400, 400}, {-400, 400}, {400, -400},
		{-736, 0}, {-720, 0}, {-704, 0}, {704, 0}, {720, 0}, {0, -736}, {0, -704}, {0, 704}, {0, 720},
		{936, 64}, {-520, -520}, {-504, -504}, {504, 504}, {-504, 504}, {504, -504}, {520, 520},
	}
	for _, seed := range []int64{0, 5} {
		s := newEndIslandsForTest(seed)
		c := NewContext(nil)
		for _, o := range origins {
			v := Volume{3, 2, 3, o[0], 0, o[1], 8, 4, 8}
			out := make([]float32, v.Size())
			s.SampleVolume(c, out, v)
			for z := range v.SizeZ {
				for x := range v.SizeX {
					want := s.Sample(c, v.BlockX(x), 0, v.BlockZ(z))
					for k := range v.SizeY {
						if got := out[v.Index(x, k, z)]; math.Float32bits(got) != math.Float32bits(want) {
							t.Fatalf("seed %d origin %v cell %d,%d,%d: got %v want %v", seed, o, x, k, z, got, want)
						}
					}
				}
			}
		}
	}
}

func BenchmarkEndOuterIslandVolume(b *testing.B) {
	s := newEndIslandsForTest(5)
	c := NewContext(nil)
	out := make([]float32, 9)
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		s.SampleVolume(c, out, Volume{3, 1, 3, int32(1600 + 16*(i%16)), 0, 1600, 8, 1, 8})
		i++
	}
}

func BenchmarkEndCentralVolume(b *testing.B) {
	s := newEndIslandsForTest(5)
	c := NewContext(nil)
	out := make([]float32, 9)
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		s.SampleVolume(c, out, Volume{3, 1, 3, int32(-256 + 16*(i%32)), 0, 0, 8, 1, 8})
		i++
	}
}
