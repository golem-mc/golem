package commands

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func emptyTicksAfter(t *testing.T, seconds, n int) int64 {
	t.Helper()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.PauseWhenEmptySeconds = seconds
	s := servertest.NewTestServer(t, cfg)
	servertest.HoldTicks(t, s)
	before, _ := s.Time()
	servertest.RunTicks(t, s, n)
	after, _ := s.Time()
	return after - before
}

func TestEmptyServerStopsTickingAfterPauseWhenEmpty(t *testing.T) {
	t.Parallel()
	advanced := emptyTicksAfter(t, 1, 60)
	if advanced != 19 {
		t.Errorf("world age advanced %d ticks in 60 empty ticks, want 19", advanced)
	}
}

func TestPausedServerResumesWhenAPlayerJoins(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.PauseWhenEmptySeconds = 1
	srv, connect := servertest.Start(t, cfg)
	servertest.RunTicks(t, srv, 40)
	paused, _ := srv.Time()
	servertest.RunTicks(t, srv, 10)
	if again, _ := srv.Time(); again != paused {
		t.Fatalf("world age moved from %d to %d while paused", paused, again)
	}

	c := connect()
	c.Login("Sleeper")
	c.Configure()
	c.SkipJoin()
	before, _ := srv.Time()
	servertest.RunTicks(t, srv, 5)
	after, _ := srv.Time()
	if after-before < 5 {
		t.Errorf("world age advanced %d ticks in 5 full ticks after a player joined, want at least 5", after-before)
	}
}
