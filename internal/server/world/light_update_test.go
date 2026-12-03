package world

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The fixtures were captured with both light layers populated on the baseline
// encoder. Using distinct array contents catches changes to layer and section
// ordering as well as coordinate encoding and mask clipping.
func TestUpdateLightPacketMatchesBaseline(t *testing.T) {
	t.Parallel()

	c := newChunk(0, 0)
	c.skyLight[1] = &fullSection
	c.skyLight[3], c.skyLight[5] = new([lightArrayLen]byte), new([lightArrayLen]byte)
	c.blockLight[2], c.blockLight[6] = new([lightArrayLen]byte), new([lightArrayLen]byte)
	for i := range lightArrayLen {
		c.skyLight[3][i], c.skyLight[5][i] = byte(i*3+1), byte(i*5+2)
		c.blockLight[2][i], c.blockLight[6][i] = byte(i*7+3), byte(i*11+4)
	}
	for _, tc := range []struct {
		name, dimension string
		pos             ChunkPos
		sky, block      uint32
	}{
		{"positive", DimensionName, ChunkPos{129, 2}, 1<<1 | 1<<3 | 1<<7, 1<<2 | 1<<8},
		{"negative-empty", DimensionName, ChunkPos{-1, -129}, 1 << 7, 1 << 8},
		{"clipped", EndName, ChunkPos{-3, 5}, 1<<1 | 1<<5 | 1<<7 | 1<<23, 1<<2 | 1<<6 | 1<<8 | 1<<23},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &World{
				dim:    dimensionShapes[tc.dimension],
				chunks: map[ChunkPos]*loadedChunk{tc.pos: {chunk: c}},
			}
			path := filepath.Join("testdata", "update_light_"+tc.name+".bin")
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			got := w.UpdateLightPacket(tc.pos, tc.sky, tc.block)
			if !bytes.Equal(got, want) {
				t.Fatalf("Update Light packet differs from %s (got %d bytes, want %d)", path, len(got), len(want))
			}
		})
	}
}

func TestUpdateLightPacketAllocations(t *testing.T) {
	pos := ChunkPos{X: -1, Z: 2}
	c := newChunk(pos.X, pos.Z)
	c.blockLight[0] = &fullSection
	w := &World{
		dim:    dimensionShapes[DimensionName],
		chunks: map[ChunkPos]*loadedChunk{pos: {chunk: c}},
	}
	if got := testing.AllocsPerRun(10, func() { w.UpdateLightPacket(pos, 0, 1) }); got != 1 {
		t.Fatalf("Update Light packet allocations = %g, want 1", got)
	}
}

func TestUpdateLightPacketSkipsEmptyMasks(t *testing.T) {
	t.Parallel()
	pos := ChunkPos{X: -1, Z: 2}
	c := newChunk(pos.X, pos.Z)
	chunks := map[ChunkPos]*loadedChunk{pos: {chunk: c}}
	overworld := &World{dim: dimensionShapes[DimensionName], chunks: chunks}
	end := &World{dim: dimensionShapes[EndName], chunks: chunks}
	for _, tc := range []struct {
		name       string
		world      *World
		pos        ChunkPos
		sky, block uint32
	}{
		{"no changes", overworld, pos, 0, 0},
		{"beyond world height", overworld, pos, 1 << lightSections, 0},
		{"outside dimension band", end, pos, 1 << 1, 1 << 23},
		{"unloaded", overworld, ChunkPos{}, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.world.UpdateLightPacket(tc.pos, tc.sky, tc.block); got != nil {
				t.Fatalf("got %d bytes, want nil", len(got))
			}
		})
	}
}
