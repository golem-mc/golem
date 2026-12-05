package commands

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/registry"
)

type gateClock struct {
	mu      sync.Mutex
	now     time.Time
	release chan struct{}
	waits   []time.Duration
}

func newGateClock() *gateClock {
	return &gateClock{now: time.Unix(2_000_000, 0), release: make(chan struct{})}
}

func (c *gateClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *gateClock) Wait(t time.Time, done <-chan struct{}) bool {
	c.mu.Lock()
	d := t.Sub(c.now)
	if d > 0 {
		c.now = c.now.Add(d)
	}
	c.mu.Unlock()
	select {
	case <-c.release:
		c.mu.Lock()
		c.waits = append(c.waits, d)
		c.mu.Unlock()
		return true
	case <-done:
		return false
	}
}

func (c *gateClock) step() { c.release <- struct{}{} }

func (c *gateClock) paced() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]time.Duration(nil), c.waits...)
}

func assertPacing(t *testing.T, clock *gateClock, want ...time.Duration) {
	t.Helper()
	servertest.PollUntil(t, 5*time.Second, func() bool { return len(clock.paced()) == len(want) })
	assertWaits(t, clock.paced(), want...)
}

func assertWaits(t *testing.T, got []time.Duration, want ...time.Duration) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("the loop paced %d waits, want %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("wait %d paced %v, want %v", i, got[i], want[i])
		}
	}
}

func TestTickFreezeHoldsTheWorldAndTellsEveryone(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	c.ChatCommand("tick freeze")
	c.ExpectTickingState(20, true)
	c.ExpectCommandFeedback("commands.tick.status.frozen")

	servertest.AwaitTicks(t, srv, 5)
	age, day := srv.Time()
	end := srv.EndClockTime()

	sand, ok := registry.FindState("minecraft:sand", nil)
	if !ok {
		t.Fatal("the registry has no sand")
	}
	c.ChatCommand("setblock 3 70 3 sand")
	servertest.AwaitCommandFeedback(t, c, "commands.setblock.success", "3", "70", "3")
	c.AwaitBlockState(3, 70, 3, sand)

	servertest.AwaitTicks(t, srv, 20)
	frozen, day2 := srv.Time()
	if age != frozen || day != day2 {
		t.Errorf("the frozen world's clocks moved: age %d -> %d, clock %d -> %d", age, frozen, day, day2)
	}
	if got := srv.EndClockTime(); got != end {
		t.Errorf("the frozen end clock moved: %d -> %d", end, got)
	}
	if got := srv.BlockAt(3, 70, 3); got != sand {
		t.Errorf("the frozen world let a hanging block go: state %d, want %d", got, sand)
	}

	c.ChatCommand("tick unfreeze")
	c.ExpectTickingState(20, false)
	c.ExpectCommandFeedback("commands.tick.status.running")
	servertest.AwaitTicks(t, srv, 3)

	moving, _ := srv.Time()
	if moving <= age {
		t.Error("the unfrozen world's age did not move again")
	}
	servertest.UntilTicks(t, srv, 100, "block at (3, 70, 3)", func() bool { return srv.BlockAt(3, 70, 3) == 0 })
	c.Disconnect()
}

func TestTickStepRunsAFrozenGameForward(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	c.ChatCommand("tick freeze")
	c.ExpectTickingState(20, true)
	c.ExpectCommandFeedback("commands.tick.status.frozen")
	servertest.AwaitTicks(t, srv, 5)
	age, _ := srv.Time()

	c.ChatCommand("tick step")
	c.ExpectTickingStep(1)
	one := int64(1)
	c.ExpectCommandFeedbackText("commands.tick.step.success", protocol.Text{Number: &one})
	servertest.UntilTicks(t, srv, 600, "condition", func() bool {
		at, _ := srv.Time()
		return at > age
	})
	servertest.AwaitTicks(t, srv, 5)
	age, _ = srv.Time()

	c.ChatCommand("tick step 5")
	c.ExpectTickingStep(5)
	five := int64(5)
	c.ExpectCommandFeedbackText("commands.tick.step.success", protocol.Text{Number: &five})
	servertest.UntilTicks(t, srv, 600, "condition", func() bool {
		at, _ := srv.Time()
		return at >= age+5
	})
	servertest.AwaitTicks(t, srv, 20)
	if at, _ := srv.Time(); at != age+5 {
		t.Errorf("the stepped game ran %d ticks, want 5", at-age)
	}

	c.ChatCommand("tick step stop")
	c.ExpectFailure("commands.tick.step.stop.fail")

	c.ChatCommand("tick step 1s")
	c.ExpectTickingStep(20)
	twenty := int64(20)
	c.ExpectCommandFeedbackText("commands.tick.step.success", protocol.Text{Number: &twenty})
	c.ChatCommand("tick step stop")
	c.ExpectTickingStep(0)
	c.ExpectCommandFeedback("commands.tick.step.stop.success")
	servertest.AwaitTicks(t, srv, 30)
	if at, _ := srv.Time(); at > age+5+21 {
		t.Errorf("the stopped step still ran %d ticks of its twenty", at-(age+5))
	}

	c.ChatCommand("tick unfreeze")
	c.ExpectTickingState(20, false)
	c.ExpectCommandFeedback("commands.tick.status.running")
	c.ChatCommand("tick step 3")
	c.ExpectFailure("commands.tick.step.fail")

	c.ChatCommand("tick sprint stop")
	c.ExpectFailure("commands.tick.sprint.stop.fail")
	c.Disconnect()
}

func TestAFrozenWorldHoldsTheFurnaces(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())
	servertest.StopTheLoop(t, srv)
	servertest.LoadFurnace(t, srv, w, "minecraft:raw_iron", 1, 1)

	srv.RunLine("tick freeze")
	srv.RunTick()
	spent, total, lit, _, ok := srv.FurnaceAt(4, 64, 0)
	if !ok {
		t.Fatal("the furnace's block entity went missing")
	}
	for range 20 {
		srv.RunTick()
	}
	spent2, total2, lit2, _, _ := srv.FurnaceAt(4, 64, 0)
	if spent2 != spent || total2 != total || lit2 != lit {
		t.Errorf("the frozen furnace cooked: (%d,%d,%d) -> (%d,%d,%d)", spent, total, lit, spent2, total2, lit2)
	}
	if spent != 0 || lit != 0 {
		t.Errorf("the furnace had cooked before the freeze lifted: spent %d, lit %d", spent, lit)
	}

	srv.RunLine("tick unfreeze")
	srv.RunTick()
	if _, _, lit3, _, _ := srv.FurnaceAt(4, 64, 0); lit3 == 0 {
		t.Error("the furnace did not light again after the freeze lifted")
	}
}

func TestAFrozenWorldStillShowsMobsWalkedIntoRange(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance = 4
	srv, c := servertest.Join(t, cfg, "Walker")

	release := srv.HoldChunk(100, 0)
	defer release()
	id := srv.SpawnMob("minecraft:cow", 100.5, 64, 0.5)
	if id == 0 {
		t.Fatal("SpawnMob came to nothing")
	}

	srv.RunLine("tick freeze")
	servertest.AwaitTicks(t, srv, 2)

	c.MoveToGround(50.5, 64, 0.5, true)
	got := c.AwaitSpawn(protocol.EntityTypeCow)
	if got.EntityID != id {
		t.Errorf("the frozen world showed cow %d, want %d", got.EntityID, id)
	}
	c.Disconnect()
}

func TestTickRateSetsTheLoopPace(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	clock := newGateClock()
	srv, _ := servertest.Start(t, cfg, func(s *server.Server) { s.SetTickClock(clock, nil) })

	out := srv.RunLine("tick rate 2")
	if len(out) != 1 || out[0].Translate != "commands.tick.rate.success" ||
		len(out[0].With) != 1 || out[0].With[0].Text != "2.0" {
		t.Errorf("tick rate answer = %+v, want the one 2.0 rate.success line", out)
	}

	clock.step()
	for range 6 {
		clock.step()
	}
	assertPacing(t, clock,
		50*time.Millisecond,
		500*time.Millisecond, 500*time.Millisecond, 500*time.Millisecond,
		500*time.Millisecond, 500*time.Millisecond, 500*time.Millisecond)
	if ticks := srv.TicksRun(); ticks < 6 {
		t.Errorf("the loop ran %d ticks, want at least the six released", ticks)
	}
}

func TestTickSprintRunsItsTicksBackToBack(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	clock := newGateClock()
	var logged strings.Builder
	log := slog.New(slog.NewTextHandler(&logged, nil))
	srv, _ := servertest.Start(t, cfg, func(s *server.Server) { s.SetTickClock(clock, log) })

	out := srv.RunLine("tick sprint 20")
	if len(out) != 1 || out[0].Translate != "commands.tick.status.sprinting" {
		t.Errorf("tick sprint answer = %+v, want the sprinting status line", out)
	}

	clock.step()
	for range 22 {
		clock.step()
	}
	wants := []time.Duration{50 * time.Millisecond}
	for range 20 {
		wants = append(wants, 0)
	}
	wants = append(wants, 50*time.Millisecond, 50*time.Millisecond)
	assertPacing(t, clock, wants...)
	if ticks := srv.TicksRun(); ticks < 21 {
		t.Errorf("the loop ran %d ticks, want at least the twenty-one a finished sprint left", ticks)
	}
	if !strings.Contains(logged.String(), "Sprint completed with") {
		t.Errorf("the finished sprint did not report:\n%s", logged.String())
	}
}

func TestTickQueryNamesTheFrozenAndSprintingState(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	c.ChatCommand("tick freeze")
	c.ExpectTickingState(20, true)
	c.ExpectCommandFeedback("commands.tick.status.frozen")
	servertest.AwaitTicks(t, srv, 5)

	c.ChatCommand("tick query")
	c.ExpectCommandFeedback("commands.tick.status.frozen")
	c.ExpectFeedbackLine("commands.tick.query.rate.running")
	c.ExpectFeedbackLine("commands.tick.query.percentiles")

	c.ChatCommand("tick sprint 100000")
	c.ExpectTickingState(20, false)
	c.ExpectCommandFeedback("commands.tick.status.sprinting")
	servertest.UntilTicks(t, srv, 600, "condition", func() bool { return srv.TicksRun() >= 20 })

	c.ChatCommand("tick query")
	c.ExpectCommandFeedback("commands.tick.status.sprinting")
	c.ExpectFeedbackLine("commands.tick.query.rate.sprinting")
	c.ExpectFeedbackLine("commands.tick.query.percentiles")

	c.ChatCommand("tick sprint stop")
	c.AwaitSprintReport()
	c.ExpectTickingState(20, true)
	c.ExpectCommandFeedback("commands.tick.sprint.stop.success")
	c.Disconnect()
}
