package server

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

// BenchmarkIdleBlockEntities is one block entity tick over 16384 block
// entities of one kind that have nothing to do.
func BenchmarkIdleBlockEntities(b *testing.B) {
	const side = 128
	y := int32(world.GroundLevel + 3)
	for _, kind := range []struct {
		name, block string
		kind        world.BlockEntityKind
	}{
		{"chest", "minecraft:barrel", world.KindBarrel},
		{"furnace", "minecraft:furnace", world.KindFurnace},
		{"brewing_stand", "minecraft:brewing_stand", world.KindBrewingStand},
		{"sign", "minecraft:oak_sign", world.KindSign},
		{"campfire", "minecraft:campfire", world.KindCampfire},
		{"jukebox", "minecraft:jukebox", world.KindJukebox},
		{"crafter", "minecraft:crafter", world.KindCrafter},
		{"beacon", "minecraft:beacon", world.KindBeacon},
		{"spawner", "minecraft:spawner", world.KindSpawner},
		{"daylight", "minecraft:daylight_detector", world.KindDaylightDetector},
		{"conduit", "minecraft:conduit", world.KindConduit},
	} {
		b.Run(kind.name, func(b *testing.B) {
			s, w := newBlockBenchServer(b, side/16)
			state := registry.MustState(kind.block, nil)
			for x := range int32(side) {
				for z := range int32(side) {
					w.SetBlock(x, y, z, state)
					w.EnsureBlockEntity(x, y, z, kind.kind)
				}
			}
			w.FlushLighting()
			holdBlockBenchChunks(b, s, w, side/16)
			for range 3 {
				w.TickTime()
				s.tickBlockEntities()
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				w.TickTime()
				s.tickBlockEntities()
			}
			b.StopTimer()
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/(side*side), "ns/entity")
		})
	}
	b.Run("none_1024chunks", func(b *testing.B) {
		s, w := newBlockBenchServer(b, 30)
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			w.TickTime()
			s.tickBlockEntities()
		}
	})
}

func BenchmarkSignTickChunkPacket(b *testing.B) {
	for _, signs := range []int32{0, 16} {
		b.Run(fmt.Sprintf("signs=%d", signs), func(b *testing.B) {
			s, w := newBlockBenchServer(b, 0)
			pos := world.ChunkPos{}
			chunk, _ := w.Acquire(pos)
			b.Cleanup(func() { w.Release(pos) })
			holdBlockBenchChunks(b, s, w, 1)

			state := registry.BlockOakSign.DefaultState()
			for x := range signs {
				w.SetBlock(x, 70, 8, state)
				be := w.EnsureBlockEntity(x, 70, 8, world.KindSign)
				be.Use(func(be *world.BlockEntity) {
					be.SignFront.SetMessages([4]string{"Hello"})
				})
			}
			w.FlushLighting()
			s.tickBlockEntities()
			packet := w.CachedChunkPacket(chunk)

			b.ReportAllocs()
			for b.Loop() {
				s.tickBlockEntities()
				if w.CachedChunkPacket(chunk) != packet {
					b.Fatal("idle sign tick replaced the cached chunk packet")
				}
			}
		})
	}
}
