package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

// BenchmarkMobWaypointSources reads 2000 mobs with attribute maps, none
// transmitting.
func BenchmarkMobWaypointSources(b *testing.B) {
	s := newWaypointBenchServer(b)
	b.ResetTimer()
	for b.Loop() {
		if n := len(s.mobWaypointSources()); n != 0 {
			b.Fatalf("%d transmitting mobs, want 0", n)
		}
	}
}

// BenchmarkMobWaypointsWithoutReceivers times tickMobWaypoints over the 2000
// pigs of BenchmarkMobWaypointSources for receiver lists that leave the scan
// nothing to track, and for one eligible receiver as the control.
func BenchmarkMobWaypointsWithoutReceivers(b *testing.B) {
	s := newWaypointBenchServer(b)
	one := func(receive float64) []waypointPlayer {
		c := &client{srv: s, out: &mailbox{}}
		c.out.released.Store(true)
		return []waypointPlayer{{c: c, w: s.allDims()[0].w, receive: receive}}
	}
	for _, tc := range []struct {
		name    string
		rule    bool
		present []waypointPlayer
	}{
		{"no-players", true, nil},
		{"rule-off", false, one(100)},
		{"range-zero", true, one(0)},
		{"eligible", true, one(100)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				s.tickMobWaypoints(tc.rule, tc.present)
			}
		})
	}
}

// newWaypointBenchServer holds 2000 pigs with attribute maps, none
// transmitting.
func newWaypointBenchServer(b *testing.B) *Server {
	s, _ := newTrackerBenchServer(b)
	for i := range 2000 {
		x, z := trackerBenchSpot(i)
		id := s.spawnMobInDim(s.allDims()[0], entity.TypePig, x, float64(world.GroundLevel), z, int64(i+1), nil)
		s.mobsMu.Lock()
		m := s.mobByEntityIDLocked(s.allDims()[0].w, id).mob
		m.SetAttributes(m.BuildAttributes(nbt.List{}))
		s.mobsMu.Unlock()
	}
	return s
}
