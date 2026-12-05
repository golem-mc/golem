package world

import (
	"bytes"
	"slices"
	"testing"
)

func TestGenerationWithTerrainEviction(t *testing.T) {
	t.Parallel()
	for _, dim := range []string{"overworld", "nether"} {
		t.Run(dim, func(t *testing.T) {
			t.Parallel()
			var generate [2]func(*Chunk)
			if dim == "overworld" {
				a, b := NewOverworldGenerator(777), NewOverworldGenerator(777)
				a.cache.cap, b.cache.cap = 4096, 2
				generate = [2]func(*Chunk){a.Generate, b.Generate}
			} else {
				a, b := NewNetherGenerator(777), NewNetherGenerator(777)
				a.cache.cap, b.cache.cap = 4096, 2
				generate = [2]func(*Chunk){a.Generate, b.Generate}
			}
			for _, pos := range []ChunkPos{{X: 3, Z: -3}, {X: 3, Z: -2}, {X: 4, Z: -2}} {
				a, b := newChunk(pos.X, pos.Z), newChunk(pos.X, pos.Z)
				generate[0](a)
				generate[1](b)
				if !bytes.Equal(encodeWhole(a), encodeWhole(b)) {
					t.Fatalf("chunk %v differs after terrain eviction", pos)
				}
				if !slices.Equal(a.pendingGenerated, b.pendingGenerated) {
					t.Fatalf("chunk %v fluid visits differ after terrain eviction", pos)
				}
			}
		})
	}
}
