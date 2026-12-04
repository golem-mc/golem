package terrain

import (
	"slices"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
)

type countedMaterialNoise struct {
	Noise
	calls int
}

func (n *countedMaterialNoise) Get3D(x, y, z float64) float32 {
	n.calls++
	return float32(x + y + z)
}

func TestBadlandsBuildSurfaceSamplesClayBandsOncePerColumn(t *testing.T) {
	rs := NewRandomState(Overworld, 12345)
	sample := &countedMaterialNoise{}
	var builder NoiseStackBuilder
	rs.Materials.clayBandsOffset = builder.Add(sample, 1, 1).Build()
	chunk, _ := buildGoldenChunk("overworld", 0, 0, 125, 3)
	biomes := &goldenBiomeSource{names: []string{"badlands"}, zoom: levelgen.BiomeZoomSeed(rs.Seed), melt: strings.Repeat("0", 256)}
	nc := NewNoiseChunk(rs, nil, rs.ChunkVolume(0, 0))
	defer nc.Recycle()

	rs.Materials.BuildSurface(chunk, 0, 0, nc, biomes, []int{0})

	if want := 16 * 16; sample.calls != want {
		t.Errorf("clay-band noise sampled %d times for %d columns", sample.calls, want)
	}
}

type countedMaterialBiomes struct {
	goldenBiomeSource
	biome, calls int
}

func (b *countedMaterialBiomes) At(_, _, _ int32) int {
	b.calls++
	return b.biome
}

type extensionMaterialNoise struct{ Noise }

func (*extensionMaterialNoise) Get3D(_, _, _ float64) float32 { return 1 }

func TestBuildSurfaceTopBiomePruningMatchesUnpruned(t *testing.T) {
	names := []string{"plains", "eroded_badlands", "frozen_ocean", "deep_frozen_ocean"}
	sets := [][]int{{0}, {0, 1}, {0, 2}, {0, 3}, {1}}
	// level puts the eroded fixture above sea level and the frozen ones under it
	levels := []int32{125, 125, 40, 40}
	for biome := range names {
		for _, set := range sets {
			if !slices.Contains(set, biome) {
				continue // the set must hold every biome the chunk samples
			}
			run := func(possible []int) (*ProtoChunk, int) {
				rs := NewRandomState(Overworld, 12345)
				m := rs.Materials
				for _, st := range []**NoiseStack{&m.badlandsSurface, &m.badlandsPillar, &m.badlandsPillarRoof, &m.icebergSurface, &m.icebergPillar, &m.icebergPillarRoof} {
					*st = new(NoiseStackBuilder).Add(&extensionMaterialNoise{}, 1, 1).Build()
				}
				chunk, _ := buildGoldenChunk("overworld", 0, 0, levels[biome], 3)
				biomes := &countedMaterialBiomes{names: names, zoom: levelgen.BiomeZoomSeed(rs.Seed), melt: strings.Repeat("0", 256), biome: biome}
				nc := NewNoiseChunk(rs, nil, rs.ChunkVolume(0, 0))
				defer nc.Recycle()
				m.BuildSurface(chunk, 0, 0, nc, biomes, possible)
				return chunk, biomes.calls
			}
			want, _ := run(nil)
			got, calls := run(set)
			ice := 0
			for x := range int32(16) {
				for z := range int32(16) {
					if got.Height(x, z) != want.Height(x, z) {
						t.Fatalf("biome %d set %v: height at %d,%d differs", biome, set, x, z)
					}
					if !slices.Equal(got.Column(x, z), want.Column(x, z)) {
						t.Fatalf("biome %d set %v: column %d,%d differs", biome, set, x, z)
					}
					for _, mat := range got.Column(x, z) {
						if mat == PackedIce {
							ice++
						}
					}
					if biome == 1 {
						// the pillar rises above the fixture and its top gets the rule's material
						h := got.Height(x, z)
						if h <= levels[biome]+10 || got.Get(x, h, z) == Air || got.Get(x, h, z) == got.defaultMat {
							t.Fatalf("set %v: eroded pillar at %d,%d tops at %d with %v", set, x, z, h, got.Get(x, h, z))
						}
					}
				}
			}
			if (biome == 2 || biome == 3) && ice == 0 {
				t.Errorf("biome %d set %v: no packed ice", biome, set)
			}
			if set[len(set)-1] == 0 && len(set) == 1 && calls > 0 {
				t.Errorf("plains-only set read the top biome %d times via At", calls)
			}
		}
	}
}
