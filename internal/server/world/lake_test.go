package world

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/registry"
)

func TestLakePredicatesControlRimAndReplacement(t *testing.T) {
	for _, rejectRim := range []bool{false, true} {
		world := newGoldenTerrain()
		r := newDecorRegion(world, newChunk(0, 0), worldMinY, worldHeight)
		r.rng.SetSeed(1)
		lava := registry.BlockLava.DefaultState()
		sulfur := registry.BlockSulfur.DefaultState()
		fluidCalls, barrierCalls := 0, 0
		cfg := lakeConfig{
			fluid: func(_ *decorRegion, p [3]int32) uint16 {
				fluidCalls++
				if p != [3]int32{0, 26, 0} {
					t.Errorf("fluid sampled at %v", p)
				}
				return lava
			},
			barrier: func(_ *decorRegion, p [3]int32) uint16 {
				barrierCalls++
				if p != [3]int32{0, 26, 0} {
					t.Errorf("barrier sampled at %v", p)
				}
				return sulfur
			},
			canPlace:       func(*decorRegion, [3]int32) bool { return !rejectRim },
			replaceFluid:   func(_ *decorRegion, p [3]int32) bool { return p[0]%2 == 0 },
			replaceBarrier: func(*decorRegion, [3]int32) bool { return false },
		}
		if placed := r.placeLake(cfg, [3]int32{8, 30, 8}); placed == rejectRim {
			t.Fatalf("rim rejection %v: placed %v", rejectRim, placed)
		}
		changed := 0
		for x := range int32(16) {
			for z := range int32(16) {
				for y := int32(26); y < 34; y++ {
					got := r.get(x, y, z)
					if got == world.at(x, y, z) {
						continue
					}
					changed++
					if rejectRim || x%2 != 0 || got == sulfur {
						t.Fatalf("replacement predicates bypassed at %d %d %d", x, y, z)
					}
				}
			}
		}
		if fluidCalls != 1 || rejectRim && (barrierCalls != 0 || changed != 0) || !rejectRim && (barrierCalls != 1 || changed == 0) {
			t.Fatalf("rim rejection %v: fluid calls %d, barrier calls %d, changes %d", rejectRim, fluidCalls, barrierCalls, changed)
		}
	}
}

// TestLakeFreezesByLocalBiome pins that a live water lake reads the biome and
// block light at each cell, keeps flowing water, and ignores water neighbors
// (checkNeighbors=false).
// vanilla: LakeFeature.place, Biome.shouldFreeze
func TestLakeFreezesByLocalBiome(t *testing.T) {
	w := newTestWorld(t, NewFlatGenerator())
	w.Acquire(ChunkPos{})
	fill := func(box BiomeBox, b registry.Biome) {
		if _, _, ok := w.FillBiomes(box, int32(b), nil); !ok {
			t.Fatal("FillBiomes: chunk not loaded")
		}
	}
	minY, maxY := w.MinY(), w.MinY()+w.Height()-1
	fill(BiomeBox{MinX: 0, MaxX: 15, MinY: minY, MaxY: maxY, MinZ: 0, MaxZ: 15}, registry.BiomeBadlands)
	fill(BiomeBox{MinX: 0, MaxX: 7, MinY: minY, MaxY: maxY, MinZ: 0, MaxZ: 11}, registry.BiomeSnowyPlains)
	const y = 0
	if got := w.Biome(1, y, 7); got != registry.BiomeSnowyPlains {
		t.Fatalf("lit cell biome = %s, want snowy plains", got.Name())
	}
	w.SetBlock(0, y, 7, registry.BlockSeaLantern.DefaultState())
	w.SetBlock(1, y, 7, waterByLevel[0])
	w.Relight(0, 7)
	if got := w.BlockLightAt(1, y, 7); got < 10 {
		t.Fatalf("lit cell block light = %d, want >= 10", got)
	}
	if got := w.BlockLightAt(2, y, 2); got >= 10 {
		t.Fatalf("unlit cell block light = %d, want < 10", got)
	}
	cfg := lakeConfig{
		fluid:          func(*decorRegion, [3]int32) uint16 { return waterByLevel[0] },
		barrier:        func(*decorRegion, [3]int32) uint16 { return registry.BlockStone.DefaultState() },
		canPlace:       func(*decorRegion, [3]int32) bool { return true },
		replaceFluid:   func(*decorRegion, [3]int32) bool { return true },
		replaceBarrier: func(*decorRegion, [3]int32) bool { return false },
	}
	r := newDecorRegion(&liveTerrain{w: w, chunks: map[ChunkPos]*shapedTerrain{}}, w.chunkIfLoaded(ChunkPos{}), w.MinY(), w.Height())
	r.rng.SetSeed(1)
	// The freeze pass reads water outside the lake's own cells.
	// Surround (2, y, 2) with flowing water so all four horizontal neighbors
	// remain water during the freeze pass, proving checkNeighbors=false.
	r.set(2, y, 2, waterByLevel[0])
	for _, n := range [][2]int32{{1, 2}, {3, 2}, {2, 1}, {2, 3}} {
		r.set(n[0], y, n[1], waterByLevel[1])
	}
	r.set(1, y, 7, waterByLevel[0])
	r.set(13, y, 13, waterByLevel[0])
	if !r.placeLake(cfg, [3]int32{8, y, 8}) {
		t.Fatal("lake not placed")
	}
	if got := r.get(2, y, 2); got != iceState {
		t.Errorf("cold surrounded source: state %d, want ice", got)
	}
	for _, n := range [][2]int32{{1, 2}, {3, 2}, {2, 1}, {2, 3}} {
		if got := r.get(n[0], y, n[1]); got != waterByLevel[1] {
			t.Errorf("cold flowing (%d,%d): state %d, want flowing water", n[0], n[1], got)
		}
	}
	if got := r.get(1, y, 7); got != waterByLevel[0] {
		t.Errorf("cold lit source: state %d, want source water", got)
	}
	if got := r.get(13, y, 13); got != waterByLevel[0] {
		t.Errorf("warm source: state %d, want source water", got)
	}
}

const snowyLakeSettings = `{"biome":"minecraft:snowy_plains","layers":[{"block":"minecraft:stone","height":64}]}`

func flatWaterLake(settings string, y int32) (*decorRegion, lakeConfig) {
	g := NewFlatOverworldGeneratorFor(1, settings)
	c := newChunk(0, 0)
	g.flat.fillLayers(c, true)
	c.SetBlock(2, y, 2, waterByLevel[0])
	c.SetBlock(0, y, 0, waterByLevel[1])
	terrain := &shapedTerrain{}
	terrain.keep(c, true)
	r := &decorRegion{
		src: g, center: c, minY: worldMinY, height: worldHeight,
		biomeCells: &cellReader{g: g}, rng: levelgen.NewWorldgenRandom(1),
	}
	r.near[r.slot(0, 0)] = terrain
	cfg := lakeConfig{
		fluid:          func(*decorRegion, [3]int32) uint16 { return waterByLevel[0] },
		barrier:        func(*decorRegion, [3]int32) uint16 { return registry.BlockStone.DefaultState() },
		canPlace:       func(*decorRegion, [3]int32) bool { return true },
		replaceFluid:   func(*decorRegion, [3]int32) bool { return true },
		replaceBarrier: func(*decorRegion, [3]int32) bool { return false },
	}
	return r, cfg
}

// TestLakeFreezesInFlatGeneration pins that lake freezing uses the flat
// preset's biome and sea level for height-adjusted temperature.
// vanilla: LakeFeature.place, Biome.shouldFreeze, FlatLevelSource.getSeaLevel
func TestLakeFreezesInFlatGeneration(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		settings string
		y        int32
	}{
		{
			name:     "snowy_plains",
			settings: snowyLakeSettings,
			y:        0,
		},
		{
			// At y=80, taiga (base 0.25) is warm under normal sea level 63
			// (y <= 63+17), but cold under flat sea level -63.
			name:     "taiga_flat_sea_level",
			settings: `{"biome":"minecraft:taiga","layers":[{"block":"minecraft:stone","height":144}]}`,
			y:        80,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r, cfg := flatWaterLake(tc.settings, tc.y)
			if !r.placeLake(cfg, [3]int32{8, tc.y, 8}) {
				t.Fatal("lake not placed")
			}
			if got := r.get(2, tc.y, 2); got != iceState {
				t.Errorf("source water at y=%d: state %d, want ice", tc.y, got)
			}
			if got := r.get(0, tc.y, 0); got != waterByLevel[1] {
				t.Errorf("flowing water at y=%d: state %d, want flowing water", tc.y, got)
			}
		})
	}
}

func BenchmarkFlatWaterLake(b *testing.B) {
	r, cfg := flatWaterLake(snowyLakeSettings, 0)
	proto := r.protoAt(0, 0)
	b.ReportAllocs()
	for b.Loop() {
		// Reset the overlay to expose the same terrain and source water each time.
		proto.release()
		proto.shapes = proto.shapes[:0]
		r.rng.SetSeed(1)
		if !r.placeLake(cfg, [3]int32{8, 0, 8}) {
			b.Fatal("lake not placed")
		}
	}
}
