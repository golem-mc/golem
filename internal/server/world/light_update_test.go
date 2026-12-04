package world

import "testing"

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
