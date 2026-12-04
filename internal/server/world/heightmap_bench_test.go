package world

import (
	"testing"

	"github.com/golem-mc/golem/registry"
)

func BenchmarkLiveColumnHeight(b *testing.B) {
	w, err := NewWorld(b.TempDir(), NewFlatGenerator())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = w.Close() })
	pos := ChunkPos{}
	w.Acquire(pos)
	b.Cleanup(func() { w.Release(pos) })

	const x, z = 8, 8
	w.SetBlock(x, 64, z, registry.BlockStone.DefaultState())
	w.SetBlock(x, 65, z, registry.BlockOakLeaves.DefaultState())
	w.SetBlock(x, 66, z, registry.BlockWater.DefaultState())
	w.SetBlock(x+1, 65, z, registry.BlockOakLeaves.DefaultState())
	w.SetBlock(x+1, 66, z, registry.BlockWater.DefaultState())

	run := func(b *testing.B, name string, height func(int32, int32) int32, qx, want int32) {
		b.Run(name, func(b *testing.B) {
			if got := height(qx, z); got != want {
				b.Fatalf("height = %d, want %d", got, want)
			}
			b.ReportAllocs()
			for b.Loop() {
				height(qx, z)
			}
		})
	}
	run(b, "NoLeavesHeight", w.NoLeavesHeight, x, 66)
	run(b, "OceanFloorHeight", w.OceanFloorHeight, x, 65)

	w.SetBlock(x, 272, z, registry.BlockStone.DefaultState())
	run(b, "NoLeavesHeightTallNeighbor", w.NoLeavesHeight, x+1, 66)
	run(b, "OceanFloorHeightTallNeighbor", w.OceanFloorHeight, x+1, 65)
}

// BenchmarkEncodeHeightmaps is the three client heightmaps of one flat chunk,
// built each time a chunk is generated, loaded or changed.
func BenchmarkEncodeHeightmaps(b *testing.B) {
	w, _ := NewWorld(b.TempDir(), NewFlatGenerator())
	b.Cleanup(func() { _ = w.Close() })
	loaded, _ := w.Acquire(ChunkPos{})
	b.ReportAllocs()
	for range b.N {
		w.encodeHeightmaps(loaded)
	}
}

// BenchmarkHeightmapsBelowHighBuild encodes a chunk with one block far above its floor.
func BenchmarkHeightmapsBelowHighBuild(b *testing.B) {
	w := &World{dim: dimensionShapes[DimensionName]}
	c := newChunk(0, 0)
	stone := registry.BlockStone.DefaultState()
	for x := range int32(sectionSize) {
		for z := range int32(sectionSize) {
			c.SetBlock(x, 63, z, stone)
		}
	}
	c.SetBlock(8, 272, 8, stone)

	b.ReportAllocs()
	for b.Loop() {
		w.encodeHeightmaps(c)
	}
}

// BenchmarkVoidChunkHeightmaps is the three client heightmaps of an empty End
// chunk, whose sections are all uniform air.
func BenchmarkVoidChunkHeightmaps(b *testing.B) {
	w := &World{dim: dimensionShapes[EndName]}
	c := newChunk(0, 0)
	b.ReportAllocs()
	for range b.N {
		w.encodeHeightmaps(c)
	}
}

// BenchmarkMotionHeightWrites is one block write per iteration in a column
// whose cached MOTION_BLOCKING height a write either leaves alone (below a
// roof) or moves (toggling the top).
func BenchmarkMotionHeightWrites(b *testing.B) {
	stone := registry.BlockStates["minecraft:stone"]
	newColumn := func(b *testing.B) *World {
		w, _ := NewWorld(b.TempDir(), NewFlatGenerator())
		b.Cleanup(func() { _ = w.Close() })
		w.Acquire(ChunkPos{})
		w.SwapBlock(8, 200, 8, stone)
		return w
	}
	b.Run("below-roof", func(b *testing.B) {
		w := newColumn(b)
		dirt := registry.BlockStates["minecraft:dirt"]
		b.ReportAllocs()
		for i := range b.N {
			s := stone
			if i&1 == 0 {
				s = dirt
			}
			w.SwapBlock(8, 64, 8, s)
		}
	})
	b.Run("toggle-top", func(b *testing.B) {
		w := newColumn(b)
		water := waterByLevel[0]
		b.ReportAllocs()
		for i := range b.N {
			s, want := water, int32(201)
			if i&1 == 1 {
				s, want = airState, 200
			}
			w.SwapBlock(8, 201, 8, s)
			if i < 4 {
				if h := w.motionBlockingHeight(8, 8); h != want {
					b.Fatalf("height = %d, want %d", h, want)
				}
			}
		}
	})
}
