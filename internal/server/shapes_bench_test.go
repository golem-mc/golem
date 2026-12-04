package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
)

func BenchmarkReconnectShapesPlain(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	for b.Loop() {
		s.reconnectShapes(w, 8, world.GroundLevel, 8)
	}
}
