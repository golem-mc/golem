package server

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
)

func BenchmarkItemFireDeltaUnchanged(b *testing.B) {
	items := make([]itemEntity, 2000)
	for i := range items {
		items[i].item = &entity.Item{ID: int32(i + 1)}
	}
	b.ReportAllocs()
	for b.Loop() {
		for i := range items {
			if delta := itemFireDelta(&items[i]); delta != nil {
				b.Fatalf("item %d sent an unchanged delta: %x", items[i].item.ID, delta)
			}
		}
	}
}

// BenchmarkTickItemsBesideBoats times one item tick of a single item far
// from a crowd of boats.
func BenchmarkTickItemsBesideBoats(b *testing.B) {
	for _, boats := range []int{0, 2000} {
		b.Run(fmt.Sprint(boats), func(b *testing.B) {
			s, w := newCommandBenchServer(b, 0)
			for cx := range int32(8) {
				for cz := range int32(8) {
					b.Cleanup(w.HoldEntityTicking(world.ChunkPos{X: cx - 4, Z: cz - 4}))
				}
			}
			ground := float64(world.GroundLevel)
			for i := range boats {
				s.spawnBoat(w, "minecraft:oak_boat", float64(i%91)-45, ground, float64(i/91)-45, 0, customName{}).boat.NoGravity = true
			}
			s.RunRconLine(fmt.Sprintf("summon item 0.5 %v 60.5 {Item:{id:\"stone\",count:1},PickupDelay:32767s,Age:-32768s}", ground+3))
			for range 5 {
				s.tickItems()
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				s.tickItems()
			}
			b.StopTimer()
			s.itemsMu.Lock()
			alive := len(s.items)
			s.itemsMu.Unlock()
			if alive != 1 {
				b.Fatalf("items alive after timing = %d, want 1", alive)
			}
		})
	}
}
