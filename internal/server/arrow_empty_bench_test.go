package server

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
)

// BenchmarkNoArrowsWithBoats measures the arrow pass with no arrow loaded
// and many hulls present: it must not snapshot the other entities.
func BenchmarkNoArrowsWithBoats(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	for i := range 200 {
		s.spawnBoat(w, "minecraft:oak_chest_boat", float64((i%20)*4), float64(world.GroundLevel), float64(10+(i/20)*4), 0, customName{})
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickArrows()
	}
}

// BenchmarkTickArrowsLodgedBeside ticks one arrow lodged in the ground beside
// 2000 bodies of one kind: the tick must not read them.
func BenchmarkTickArrowsLodgedBeside(b *testing.B) {
	for _, kind := range []struct{ name, summon string }{
		{"nothing", ""},
		{"stands", "armor_stand %d %d %d {NoGravity:1b}"},
		{"boats", "oak_boat %d %d %d {NoGravity:1b}"},
		{"minecarts", "minecart %d %d %d {NoGravity:1b}"},
		{"frames", "item_frame %d %d %d {Fixed:1b,NoGravity:1b}"},
	} {
		b.Run(kind.name, func(b *testing.B) {
			s, w := newCommandBenchServer(b, 0)
			for x := int32(-4); x <= 10; x++ {
				for z := int32(-4); z <= 3; z++ {
					b.Cleanup(w.HoldEntityTicking(world.ChunkPos{X: x, Z: z}))
				}
			}
			w.FlushLighting()
			if kind.summon != "" {
				for i := range 2000 {
					s.RunRconLine("summon " + fmt.Sprintf(kind.summon, 70+i%45*2, world.GroundLevel, -45+i/45*2))
				}
			}
			if n := len(s.armorStands) + len(s.boats) + len(s.minecarts) + len(s.frames); kind.summon != "" && n != 2000 {
				b.Fatalf("%d bodies, want 2000", n)
			}
			s.RunRconLine(fmt.Sprintf("summon arrow 0.5 %d 60.5 {inGround:1b,life:0s}", world.GroundLevel))
			if len(s.arrows) != 1 {
				b.Fatalf("%d arrows, want 1", len(s.arrows))
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := range b.N {
				// A lodged arrow despawns after 1200 ticks.
				if i%600 == 0 {
					b.StopTimer()
					s.arrowsMu.Lock()
					s.arrows[0].arrow.Life = 0
					s.arrowsMu.Unlock()
					b.StartTimer()
				}
				s.tickArrows()
			}
			if len(s.arrows) != 1 {
				b.Fatal("the arrow despawned")
			}
		})
	}
}
