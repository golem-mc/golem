package sleep

import (
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestTimeAdvancesInTickLoop(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = t.TempDir()

	srv, _ := servertest.Start(t, cfg)

	age, _ := srv.Time()
	before := age
	servertest.PollUntil(t, 2*time.Second, func() bool {
		age, _ = srv.Time()
		return age > before+2
	})
}

func TestTimeSurvivesRestart(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = t.TempDir()

	srv, _ := servertest.Start(t, cfg)
	servertest.PollUntil(t, 3*time.Second, func() bool {
		age, _ := srv.Time()
		return age > 10
	})
	age, _ := srv.Time()
	srv.Shutdown()

	restarted := *cfg
	srv2, _ := servertest.Start(t, &restarted)
	defer srv2.Shutdown()
	againAge, _ := srv2.Time()
	if againAge < age {
		t.Errorf("world age after restart = %d, want at least %d (the clock the first server reached)", againAge, age)
	}
}

func TestClientReceivesUpdateTimeOnJoin(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = t.TempDir()

	srv, c := servertest.Dial(t, cfg)
	servertest.PollUntil(t, 2*time.Second, func() bool {
		age, _ := srv.Time()
		return age > 5
	})

	c.Login("Testificate")
	c.Configure()
	data := c.AwaitPlay(protocol.IDPlayUpdateTime)

	r := protocol.NewReader(data)
	worldAge := r.ReadI64()
	if got := r.ReadVarInt(); got != 2 {
		t.Fatalf("clocks = %d, want 2 (every registry clock)", got)
	}
	overworldID := registry.MustID("minecraft:world_clock", "minecraft:overworld")
	endID := registry.MustID("minecraft:world_clock", "minecraft:the_end")
	for _, want := range []struct {
		name string
		id   int32
	}{
		{"minecraft:overworld", overworldID},
		{"minecraft:the_end", endID},
	} {
		if got := r.ReadVarInt(); got != want.id {
			t.Errorf("%s entry carries clock ID %d, want %d", want.name, got, want.id)
		}
		dayTime := r.ReadVarLong()
		if got := r.ReadF32(); got != 0 {
			t.Errorf("%s entry fractional time = %g, want 0", want.name, got)
		}
		if rate := r.ReadF32(); rate != 1 {
			t.Errorf("%s entry rate = %g, want 1 (one clock tick per client tick)", want.name, rate)
		}
		if dayTime != worldAge {
			t.Errorf("%s entry time = %d, want %d (the ticks since the world began)", want.name, dayTime, worldAge)
		}
	}
	if err := r.Err(); err != nil {
		t.Fatalf("update time: %v", err)
	}
	if r.Remaining() != 0 {
		t.Errorf("update time has %d bytes left over", r.Remaining())
	}
	if worldAge < 5 {
		t.Errorf("world age = %d, want at least 5 (the clock had advanced before the join)", worldAge)
	}
}
