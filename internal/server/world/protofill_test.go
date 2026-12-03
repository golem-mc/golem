package world

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/server/world/terrain"
	"github.com/golem-mc/golem/registry"
)

// TestFillFromProtoMatchesSetBlock checks the bulk copy against one SetBlock
// per cell: blocks, section counts and light marks, with and without keepAir, over a
// chunk that already holds blocks.
func TestFillFromProtoMatchesSetBlock(t *testing.T) {
	t.Parallel()
	var states [256]uint16
	for i, name := range []string{"air", "stone", "lava", "glowstone", "magma_block", "sculk_catalyst", "lightning_rod", "sculk_sensor", "stone_pressure_plate", "oak_fence"} {
		s, ok := registry.FindState("minecraft:"+name, nil)
		if !ok {
			t.Fatalf("no %s", name)
		}
		states[i] = s
	}
	rng := rand.New(rand.NewPCG(1, 2))
	dense := terrain.NewProtoChunk(0, 256, terrain.Stone)
	for z := range int32(16) {
		for x := range int32(16) {
			for y := range int32(256) {
				// Sparse above 64 and empty above 192, so sections come out
				// mixed, uniform and untouched.
				if m := terrain.Material(rng.IntN(10)); y < 64 || (y < 192 && rng.IntN(16) == 0) {
					dense.Set(x, y, z, m)
				}
			}
		}
	}
	// One section of fence, so the uniform fill counts shape blocks too.
	for z := range int32(16) {
		for x := range int32(16) {
			for y := int32(128); y < 144; y++ {
				dense.Set(x, y, z, terrain.Material(9))
			}
		}
	}
	// Few enough light changes to stay under maxLightCells, so the cells
	// themselves are compared.
	sparse := terrain.NewProtoChunk(0, 256, terrain.Stone)
	for i := range int32(12) {
		sparse.Set(i, 3+i*17, 15-i, terrain.Material(2+i%2)) // lava, glowstone
	}
	// Spans y=8..39: partial bottom (0..15), full-height (16..31), partial top (32..47).
	uniformOverlap := terrain.NewProtoChunk(8, 32, terrain.Stone)
	for z := range int32(16) {
		for x := range int32(16) {
			for y := int32(8); y < 40; y++ {
				if (x+y+z)%2 == 0 {
					uniformOverlap.Set(x, y, z, terrain.Stone)
				}
			}
		}
	}
	stone := states[1]
	for _, tc := range []struct {
		name  string
		proto *terrain.ProtoChunk
		setup func(*Chunk)
	}{
		{name: "dense", proto: dense},
		{name: "sparse", proto: sparse},
		{
			name:  "uniformOverlap",
			proto: uniformOverlap,
			setup: func(c *Chunk) {
				c.sections[(0-worldMinY)/sectionSize].setAll(states[9])
				c.sections[(16-worldMinY)/sectionSize].setAll(states[3])
				c.sections[(32-worldMinY)/sectionSize].setAll(states[4])
			},
		},
	} {
		proto := tc.proto
		for _, keepAir := range []bool{false, true} {
			want, got := newChunk(0, 0), newChunk(0, 0)
			for _, c := range []*Chunk{want, got} {
				if tc.setup != nil {
					tc.setup(c)
				} else {
					for x := range int32(16) {
						c.SetBlock(x, 100, x, stone)
						c.SetBlock(x, 101, x, registry.BlockOakLeaves.DefaultState())
						c.SetBlock(x, -10, 15-x, stone)
					}
				}
				c.lightDirty, c.lightCells, c.lightOverflow = [sectionSize]uint16{}, nil, false
			}
			for z := range int32(16) {
				for x := range int32(16) {
					for y := proto.MinY(); y <= proto.MaxY(); y++ {
						if m := proto.Get(x, y, z); !keepAir || m != terrain.Air {
							want.SetBlock(x, y, z, states[m])
						}
					}
				}
			}
			got.fillFromProto(proto, &states, keepAir)
			var shapeSections, uniformShapes int
			for sy := range want.sections {
				w, g := &want.sections[sy], &got.sections[sy]
				checkRandomTickCount(t, w)
				checkRandomTickCount(t, g)
				for i := range blocksPerSection {
					if w.at(i) != g.at(i) {
						t.Fatalf("%s keepAir %v: section %d index %d: got %d, want %d", tc.name, keepAir, sy, i, g.at(i), w.at(i))
					}
				}
				if !sameCounts(w, g) {
					t.Errorf("%s keepAir %v: section %d counts differ", tc.name, keepAir, sy)
				}
				if g.shapes.Load() > 0 {
					shapeSections++
				}
				if g.shapes.Load() == blocksPerSection {
					uniformShapes++
				}
			}
			if tc.proto == dense && (shapeSections == 0 || uniformShapes == 0) {
				t.Errorf("keepAir %v: shape counts %d sections, %d uniform; want both positive", keepAir, shapeSections, uniformShapes)
			}
			if got.lightDirty != want.lightDirty || got.lightBands != want.lightBands || got.lightOverflow != want.lightOverflow {
				t.Errorf("%s keepAir %v: light marks differ", tc.name, keepAir)
			}
			if tc.proto == sparse {
				if want.lightOverflow {
					t.Fatalf("%s keepAir %v: light cells overflowed", tc.name, keepAir)
				}
				if len(want.lightCells) == 0 {
					t.Fatalf("%s keepAir %v: no light cells marked", tc.name, keepAir)
				}
				if !slices.Equal(sortedCells(got.lightCells), sortedCells(want.lightCells)) {
					t.Errorf("%s keepAir %v: light cells differ", tc.name, keepAir)
				}
			}
		}
	}
}

func TestFillFromProtoKeepsOverflowMarksAfterPartialRelight(t *testing.T) {
	t.Parallel()
	c := newChunk(0, 0)
	stone := registry.BlockStone.DefaultState()
	for i := range int32(maxLightCells + 1) {
		c.SetBlock(i%sectionSize, worldMinY+i/(sectionSize*sectionSize), i/sectionSize%sectionSize, stone)
	}

	// Clearing one column frees sparse capacity while other columns still overflow.
	c.lightDirty[1] &^= 1
	c.dropLightCells(1, 1, 0, 0)
	if !c.lightOverflow || len(c.lightCells) >= maxLightCells {
		t.Fatal("expected overflow with room in the sparse list")
	}
	cells := slices.Clone(c.lightCells)
	dirty := c.lightDirty

	const y = worldMinY + sectionSize
	proto := terrain.NewProtoChunk(y, sectionSize, terrain.Stone)
	proto.Set(0, y, 0, terrain.Stone) // Already dirty column in a new band.
	proto.Set(1, y, 0, terrain.Stone) // Clean column in the same band.
	var states [256]uint16
	states[terrain.Stone] = stone
	c.fillFromProto(proto, &states, true)

	// Ordinary writes must still mark new bands while the sparse list is capped.
	c.SetBlock(0, y+sectionSize, 0, stone)
	dirty[1] |= 1
	if c.lightDirty != dirty || c.lightBands != 0b1110 || !c.lightOverflow {
		t.Fatalf("overflow marks: columns %x, bands %b, overflow %v", c.lightDirty, c.lightBands, c.lightOverflow)
	}
	if !slices.Equal(c.lightCells, cells) {
		t.Fatal("light cells were recorded after overflow")
	}
}

func sortedCells(cells []uint32) []uint32 {
	return slices.Sorted(slices.Values(cells))
}

func TestFillFromProtoPreservesInitialStateAcrossPaletteGrowth(t *testing.T) {
	t.Parallel()
	first := registry.BlockStone.DefaultState()
	proto := terrain.NewProtoChunk(worldMinY, sectionSize, terrain.Stone)
	var states [256]uint16
	for i := 1; i < len(states); i++ {
		states[i] = first + uint16(i)
		proto.Set(int32(i&15), worldMinY, int32(i>>4), terrain.Material(i))
	}
	c := newChunk(0, 0)
	s := &c.sections[0]
	s.setAll(first)
	// This preserved block is the 257th distinct state, forcing direct storage.
	extra := first + uint16(len(states))
	c.SetBlock(0, worldMinY+1, 0, extra)

	c.fillFromProto(proto, &states, true)
	if b := s.blocks.Load(); b == nil || b.bits != directBits {
		t.Fatal("expected the mixed section to grow to direct storage")
	}
	for i := range blocksPerSection {
		want := first
		switch {
		case i > 0 && i < len(states):
			want = states[i]
		case i == sectionSize*sectionSize:
			want = extra
		}
		if got := s.at(i); got != want {
			t.Fatalf("index %d: got %d, want %d", i, got, want)
		}
	}
}

func BenchmarkCopyOverworldProto(b *testing.B) {
	g := NewOverworldGenerator(5)
	coords := [4][2]int32{{0, 0}, {7, 3}, {14, 6}, {21, 9}}
	var protos [len(coords)]*terrain.ProtoChunk
	for i, pos := range coords {
		x, z := pos[0], pos[1]
		proto := terrain.NewProtoChunk(worldMinY, worldHeight, terrain.Stone)
		chunk := overworldMaterialChunk{proto, newChunk(x, z)}
		mask := g.state.BuildTerrain(chunk, x, z, g.beardifierAt(x, z), g.terrainBiomes(x, z))
		mask.Recycle()
		protos[i] = proto
	}

	i := 0
	for b.Loop() {
		x, z := coords[i][0], coords[i][1]
		c := newChunk(x, z)
		c.fillFromProto(protos[i], &g.materialStates, true)
		i = (i + 1) % len(protos)
	}
}
