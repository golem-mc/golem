package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/google/uuid"
)

func TestPollFramesSeesALateNeighbour(t *testing.T) {
	s, w := newTrackerBenchServer(t)
	a := newFrame(s.nextEntity(), uuid.New(), w, 0, world.GroundLevel, 0, 1, false)
	frameTracker.register(s, a)
	a.checkInterval = 100
	pollHanging(s, &frameHanging)
	if len(s.frames) != 1 {
		t.Fatalf("%d frames after a clean poll, want 1", len(s.frames))
	}
	b := newFrame(s.nextEntity(), uuid.New(), w, 0, world.GroundLevel, 0, 1, false)
	frameTracker.register(s, b)
	a.checkInterval, b.checkInterval = 100, 100
	pollHanging(s, &frameHanging)
	if len(s.frames) != 0 {
		t.Fatalf("%d frames after two overlapped, want 0", len(s.frames))
	}
}
