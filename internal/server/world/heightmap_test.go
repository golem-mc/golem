package world

import (
	"encoding/binary"
	"testing"

	"github.com/golem-mc/golem/registry"
)

// TestHeightmapColumn checks one column's three heightmaps against vanilla's
// predicates: WORLD_SURFACE counts anything that is not air, both motion maps
// count blocksMotion() or a non-empty fluid state, and only
// MOTION_BLOCKING_NO_LEAVES drops the leaves. vanilla: Heightmap.Types
func TestHeightmapColumn(t *testing.T) {
	t.Parallel()

	stone := registry.BlockStates["minecraft:stone"]
	leaves := rsState(t, "minecraft:oak_leaves", nil)
	water := rsState(t, "minecraft:water", nil)
	waterlogged := rsState(t, "minecraft:ladder", map[string]string{"facing": "north", "waterlogged": "true"})
	seagrass := rsState(t, "minecraft:tall_seagrass", map[string]string{"half": "lower"})
	caveAir := rsState(t, "minecraft:cave_air", nil)

	for _, tc := range []struct {
		name                      string
		dim                       string
		blocks                    map[[3]int32]uint16
		surface, motion, noLeaves int32
	}{
		{
			// A leaf blocks motion, so it tops MOTION_BLOCKING but is left
			// out of MOTION_BLOCKING_NO_LEAVES.
			"leaves", DimensionName,
			map[[3]int32]uint16{{0, 63, 0}: stone, {0, 64, 0}: leaves},
			129, 129, 128,
		},
		{
			// A water column tops both motion maps at its surface.
			"water column", DimensionName,
			map[[3]int32]uint16{{0, 63, 0}: stone, {0, 64, 0}: water, {0, 65, 0}: water},
			130, 130, 130,
		},
		{
			// A waterlogged block holds water, so it blocks motion too.
			"waterlogged block", DimensionName,
			map[[3]int32]uint16{{0, 63, 0}: stone, {0, 64, 0}: waterlogged},
			129, 129, 129,
		},
		{
			// An always-water plant holds a water source in every state.
			"water plant", DimensionName,
			map[[3]int32]uint16{{0, 63, 0}: stone, {0, 64, 0}: seagrass},
			129, 129, 129,
		},
		{
			// A column of air reads zero in every map.
			"empty column", DimensionName,
			nil,
			0, 0, 0,
		},
		{
			// The overworld's top block is y=319: 384 above the floor.
			"world top", DimensionName,
			map[[3]int32]uint16{{0, 319, 0}: stone},
			384, 384, 384,
		},
		{
			// cave_air is air, so it is not ground.
			"cave air", DimensionName,
			map[[3]int32]uint16{{0, 63, 0}: stone, {0, 64, 0}: caveAir},
			128, 128, 128,
		},
		{
			"void air and unknown state", DimensionName,
			map[[3]int32]uint16{{0, 63, 0}: stone, {0, 64, 0}: registry.BlockVoidAir.DefaultState(), {0, 65, 0}: 65535},
			128, 128, 128,
		},
		{
			// The nether is 256 tall from y=0, so its top block reads 256.
			"nether", NetherName,
			map[[3]int32]uint16{{0, 254, 0}: stone, {0, 255, 0}: leaves},
			256, 256, 255,
		},
		{
			// The end is 256 tall from y=0 too; its floor block reads one.
			"end", EndName,
			map[[3]int32]uint16{{0, 0, 0}: stone},
			1, 1, 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := &World{dim: dimensionShapes[tc.dim]}
			c := newChunk(0, 0)
			for pos, state := range tc.blocks {
				c.SetBlock(pos[0], pos[1], pos[2], state)
			}
			surface, motion, noLeaves := w.heightmapColumn(c, 0, 0)
			if surface != tc.surface || motion != tc.motion || noLeaves != tc.noLeaves {
				t.Errorf("surface/motion/noLeaves = %d/%d/%d, want %d/%d/%d",
					surface, motion, noLeaves, tc.surface, tc.motion, tc.noLeaves)
			}
		})
	}

	t.Run("high block above a gap", func(t *testing.T) {
		t.Parallel()
		w := &World{dim: dimensionShapes[DimensionName]}
		c := newChunk(0, 0)
		c.SetBlock(8, 63, 8, stone)
		c.SetBlock(9, 63, 8, stone)
		c.SetBlock(8, 272, 8, stone)
		for _, tc := range []struct{ x, want int32 }{{8, 337}, {9, 128}, {10, 0}} {
			surface, motion, noLeaves := w.heightmapColumn(c, tc.x, 8)
			if surface != tc.want || motion != tc.want || noLeaves != tc.want {
				t.Errorf("column (%d, 8): surface/motion/noLeaves = %d/%d/%d, want all %d",
					tc.x, surface, motion, noLeaves, tc.want)
			}
		}
	})
}

// TestNoLeavesHeight checks the world scan MOTION_BLOCKING_NO_LEAVES reads
// against real chunk storage: the leaf exclusion drops a canopy's leaves down
// to the ground, and a column with no ground, or in a chunk that is not loaded,
// reads one below the world floor. vanilla:
// Heightmap.Types.MOTION_BLOCKING_NO_LEAVES
func TestNoLeavesHeight(t *testing.T) {
	t.Parallel()

	ground := registry.BlockStates["minecraft:grass_block"]
	leaves := rsState(t, "minecraft:oak_leaves", nil)

	c := newChunk(0, 0)
	c.SetBlock(3, 63, 5, ground)
	c.SetBlock(3, 64, 5, leaves)

	w := &World{
		dim:    dimensionShapes[DimensionName],
		chunks: map[ChunkPos]*loadedChunk{{X: 0, Z: 0}: {chunk: c}},
	}
	for _, tc := range []struct {
		name string
		x, z int32
		want int32
	}{
		{"leaves above ground", 3, 5, 63},
		{"empty column", 1, 1, w.dim.minY - 1},
		{"unloaded column", 40, 5, w.dim.minY - 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := w.NoLeavesHeight(tc.x, tc.z); got != tc.want {
				t.Errorf("NoLeavesHeight(%d, %d) = %d, want %d", tc.x, tc.z, got, tc.want)
			}
		})
	}
}

func TestLiveColumnHeightMatchesFullScan(t *testing.T) {
	t.Parallel()

	for _, dim := range []string{DimensionName, NetherName, EndName} {
		t.Run(dim, func(t *testing.T) {
			t.Parallel()
			c := newChunk(0, 0)
			w := &World{
				dim:    dimensionShapes[dim],
				chunks: map[ChunkPos]*loadedChunk{{}: {chunk: c}},
			}
			floor := w.dim.minY
			ceiling := floor + w.dim.height - 1
			queries := []struct {
				name   string
				height func(int32, int32) int32
				counts *[65536]bool
			}{
				{"NoLeavesHeight", w.NoLeavesHeight, &noLeavesBlockingByState},
				{"OceanFloorHeight", w.OceanFloorHeight, &oceanFloorByState},
			}
			check := func(chunk *Chunk, x, z int32) {
				t.Helper()
				for _, query := range queries {
					want := floor - 1
					if chunk != nil {
						for y := ceiling; y >= floor; y-- {
							if query.counts[chunk.BlockAt(x, y, z)] {
								want = y
								break
							}
						}
					}
					if got := query.height(x, z); got != want {
						t.Errorf("%s(%d, %d) = %d, want %d", query.name, x, z, got, want)
					}
				}
			}

			check(c, 8, 8)
			check(nil, -1, 8)

			stone := registry.BlockStone.DefaultState()
			leaves := registry.BlockOakLeaves.DefaultState()
			c.SetBlock(8, floor, 8, stone)
			c.SetBlock(8, floor+1, 8, leaves)
			c.SetBlock(9, floor, 8, stone)
			c.SetBlock(9, floor+1, 8, leaves)
			c.SetBlock(9, floor+2, 8, registry.BlockWater.DefaultState())
			check(c, 8, 8)
			check(c, 9, 8)
			check(c, 10, 8)

			c.SetBlock(8, ceiling, 8, stone)
			check(c, 8, 8)
			check(c, 9, 8)
		})
	}
}

// TestHeightmapTopMatchesFullScan checks the shared top-section bound against
// a scan of every block in the dimension, for a void chunk, blocks at each
// dimension limit, one high block and storage below the dimension floor.
func TestHeightmapTopMatchesFullScan(t *testing.T) {
	t.Parallel()

	stone := registry.BlockStates["minecraft:stone"]
	for _, tc := range []struct {
		name   string
		dim    string
		blocks map[[3]int32]uint16
	}{
		{"void end", EndName, nil},
		{"end limits", EndName, map[[3]int32]uint16{{0, 0, 0}: stone, {15, 255, 15}: stone}},
		{"end high one column", EndName, map[[3]int32]uint16{{7, 200, 3}: stone}},
		{"end below floor", EndName, map[[3]int32]uint16{{1, -5, 1}: stone}},
		{"overworld limits", DimensionName, map[[3]int32]uint16{{0, -64, 0}: stone, {15, 319, 15}: stone}},
		{"overworld void", DimensionName, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := &World{dim: dimensionShapes[tc.dim]}
			c := newChunk(0, 0)
			for pos, state := range tc.blocks {
				c.SetBlock(pos[0], pos[1], pos[2], state)
			}
			got := decodeHeightmaps(t, w.encodeHeightmaps(c), heightmapBits(w.dim.height))
			for lx := range int32(16) {
				for lz := range int32(16) {
					var want [3]int32
					for y := w.dim.minY + w.dim.height - 1; y >= w.dim.minY; y-- {
						state := c.BlockAt(lx, y, lz)
						if IsAirState(state) {
							continue
						}
						raw := y - w.dim.minY + 1
						if want[0] == 0 {
							want[0] = raw
						}
						if want[1] == 0 && motionBlockingByState[state] {
							want[1] = raw
						}
						if want[2] == 0 && noLeavesBlockingByState[state] {
							want[2] = raw
						}
					}
					i := lz*16 + lx
					if g := [3]int32{got[0][i], got[1][i], got[2][i]}; g != want {
						t.Fatalf("column %d,%d = %v, want %v", lx, lz, g, want)
					}
					s, m, n := w.heightmapColumn(c, lx, lz)
					if [3]int32{s, m, n} != want {
						t.Fatalf("heightmapColumn %d,%d = %d/%d/%d, want %v", lx, lz, s, m, n, want)
					}
				}
			}
		})
	}
}

// decodeHeightmaps unpacks the three maps of an encodeHeightmaps payload; every
// varint in it fits one byte.
func decodeHeightmaps(t *testing.T, b []byte, bits int) [3][256]int32 {
	t.Helper()
	perLong := 64 / bits
	longs := (256 + perLong - 1) / perLong
	if b[0] != 3 {
		t.Fatalf("map count %d, want 3", b[0])
	}
	b = b[1:]
	var out [3][256]int32
	for k := range 3 {
		if int(b[1]) != longs {
			t.Fatalf("map %d has %d longs, want %d", k, b[1], longs)
		}
		b = b[2:]
		for i := range 256 {
			word := binary.BigEndian.Uint64(b[i/perLong*8:])
			out[k][i] = int32(word >> (i % perLong * bits) & (1<<bits - 1))
		}
		b = b[longs*8:]
	}
	return out
}
