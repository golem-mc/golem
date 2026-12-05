package servertest_test

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func offline() *config.Config {
	cfg := config.Default()
	cfg.OnlineMode = false
	return cfg
}

func TestHeldLoopRunsTheTicksAsked(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, offline(), "Testificate")

	servertest.HoldTicks(t, srv)
	before := srv.TicksRun()
	servertest.RunTicks(t, srv, 5)
	if got := srv.TicksRun() - before; got != 5 {
		t.Fatalf("RunTicks(5) ran %d ticks, want 5", got)
	}
	c.ExpectNoneWithinTicks(srv, 0, servertest.PacketIs(protocol.IDPlayPlayerChat))
	if got := srv.TicksRun() - before; got != 5 {
		t.Fatalf("a barrier alone ran %d ticks, want none", got-5)
	}
	servertest.RunTicks(t, srv, 100)
	if got := srv.TicksRun() - before; got != 105 {
		t.Fatalf("RunTicks(100) ran %d ticks, want 100", got-5)
	}
}

func TestHeldReadStopsAtTheTick(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, offline(), "Testificate")

	servertest.HoldTicks(t, srv)
	c.Settle()
	c.ExpectWithinTicks(srv, 21, protocol.IDPlayUpdateTime)
	before := srv.TicksRun()
	c.ExpectWithinTicks(srv, 40, protocol.IDPlayUpdateTime)
	if got := srv.TicksRun() - before; got != 20 {
		t.Fatalf("the next time sync came %d ticks on, want 20", got)
	}
}
