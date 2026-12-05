package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func hangingBenchSpot(i int) (x, y, z int32) {
	fx, fz := trackerBenchSpot(i)
	return int32(fx), world.GroundLevel + 1, int32(fz)
}

func BenchmarkTickPaintingsTracked(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	dims := registry.PaintingVariants[0]
	for i := range trackerBenchBodies {
		x, y, z := hangingBenchSpot(i)
		p := newPainting(s.nextEntity(), uuid.New(), w, x, y, z, 3, 0, dims.Width, dims.Height)
		p.checkInterval = -1 << 30
		paintingTracker.register(s, p)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickPaintings()
	}
	b.StopTimer()
	if n := len(s.paintings); n != trackerBenchBodies {
		b.Fatalf("%d paintings after the run, want %d", n, trackerBenchBodies)
	}
}

func BenchmarkTickFramesTracked(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	for i := range trackerBenchBodies {
		x, y, z := hangingBenchSpot(i)
		f := newFrame(s.nextEntity(), uuid.New(), w, x, y, z, 3, false)
		f.checkInterval = -1 << 30
		frameTracker.register(s, f)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickFrames()
	}
	b.StopTimer()
	if n := len(s.frames); n != trackerBenchBodies {
		b.Fatalf("%d frames after the run, want %d", n, trackerBenchBodies)
	}
}

func BenchmarkTickKnotsTracked(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	for i := range trackerBenchBodies {
		x, y, z := hangingBenchSpot(i)
		k, _, _ := s.tieKnot(w, x, y, z)
		k.checkInterval = -1 << 30
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickKnots()
	}
	b.StopTimer()
	if n := len(s.knots); n != trackerBenchBodies {
		b.Fatalf("%d knots after the run, want %d", n, trackerBenchBodies)
	}
}

func BenchmarkTickFixturesTracked(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	for i := range trackerBenchBodies {
		x, z := trackerBenchSpot(i)
		ent := fixtureOfTag(s, w, summonTag(nbt.Compound{}, entity.FixtureTextDisplay, x, float64(world.GroundLevel)+1, z))
		fixtureTracker.register(s, ent)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.tickFixtureTracking()
	}
	b.StopTimer()
	if n := len(s.fixtures); n != trackerBenchBodies {
		b.Fatalf("%d fixtures after the run, want %d", n, trackerBenchBodies)
	}
}
