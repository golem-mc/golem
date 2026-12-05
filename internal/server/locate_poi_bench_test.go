package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func BenchmarkLocatePoiAbsent(b *testing.B) {
	s, w := newCommandBenchServer(b, 0)
	for cx := int32(-10); cx <= 10; cx++ {
		for cz := int32(-10); cz <= 10; cz++ {
			pos := world.ChunkPos{X: cx, Z: cz}
			w.Acquire(pos)
			b.Cleanup(func() { w.Release(pos) })
		}
	}
	w.FlushLighting()
	b.ResetTimer()
	for b.Loop() {
		s.RunRconLine("locate poi minecraft:home")
	}
}

func BenchmarkVillagePOIs(b *testing.B) {
	s, w := newCommandBenchServer(b, 0)
	bed, ok := registry.FindState("minecraft:red_bed", map[string]string{"part": "head"})
	if !ok {
		b.Fatal("no red bed head state")
	}
	lectern, _ := registry.BlockByName("minecraft:lectern")
	for i := range 100 {
		s.SetBlock(int32(i%10), -60, int32(i/10), bed)
		s.SetBlock(int32(i%10), -58, int32(i/10), lectern.DefaultState())
	}
	w.FlushLighting()
	view := &villageView{dim: s.allDims()[0]}
	isHome := func(k rules.POIKind) bool { return k == rules.POIHome }
	if n := len(view.POIs(isHome, 8, -60, 8, 48)); n != 100 {
		b.Fatalf("found %d beds, want 100", n)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		view.POIs(isHome, 8, -60, 8, 48)
	}
}
