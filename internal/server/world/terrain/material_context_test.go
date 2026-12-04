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
	for biome := range names {
		for _, set := range sets {
			if !slices.Contains(set, biome) {
				continue // the set must hold every biome the chunk samples
			}
			run := func(possible []int) (*ProtoChunk, int) {
				rs := NewRandomState(Overworld, 12345)
				rs.Materials.badlandsSurface = new(NoiseStackBuilder).Add(&extensionMaterialNoise{}, 1, 1).Build()
				rs.Materials.badlandsPillar = new(NoiseStackBuilder).Add(&extensionMaterialNoise{}, 1, 1).Build()
				rs.Materials.badlandsPillarRoof = new(NoiseStackBuilder).Add(&extensionMaterialNoise{}, 1, 1).Build()
				chunk, _ := buildGoldenChunk("overworld", 0, 0, 125, 3)
				biomes := &countedMaterialBiomes{goldenBiomeSource: goldenBiomeSource{names: names, zoom: levelgen.BiomeZoomSeed(rs.Seed), melt: strings.Repeat("0", 256)}, biome: biome}
				nc := NewNoiseChunk(rs, nil, rs.ChunkVolume(0, 0))
				defer nc.Recycle()
				rs.Materials.BuildSurface(chunk, 0, 0, nc, biomes, possible)
				return chunk, biomes.calls
			}
			want, _ := run(nil)
			got, calls := run(set)
			for x := range int32(16) {
				for z := range int32(16) {
					if got.Height(x, z) != want.Height(x, z) {
						t.Fatalf("biome %d set %v: height at %d,%d differs", biome, set, x, z)
					}
					for y := got.MinY(); y <= got.MaxY(); y++ {
						if got.Block(x, y, z) != want.Block(x, y, z) {
							t.Fatalf("biome %d set %v: block at %d,%d,%d differs", biome, set, x, y, z)
						}
					}
				}
			}
			if set[len(set)-1] == 0 && len(set) == 1 && calls > 0 {
				t.Errorf("plains-only set read the top biome %d times via At", calls)
			}
		}
	}
}
