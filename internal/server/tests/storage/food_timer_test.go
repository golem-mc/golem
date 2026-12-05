package storage

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

func TestFoodTickTimerSurvivesARejoin(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalTestConfig()
	srv, connect := servertest.Start(t, cfg)

	c := connect().Join("Hungry")
	servertest.HoldTicks(t, srv)
	srv.SetHealth("Hungry", 20)
	srv.SetFood("Hungry", 0)
	servertest.RunTicks(t, srv, 60)
	if got := srv.PlayerHealth("Hungry"); got != 20 {
		t.Fatalf("health = %v before the rejoin, want 20 (no bite yet)", got)
	}
	c.Disconnect()

	root := servertest.ReadPlayerFile(t, servertest.PlayerFile(cfg.LevelName, "Hungry"))
	if timer, ok := nbt.Get[nbt.Int](root, "foodTickTimer"); !ok || timer != 60 {
		t.Errorf("foodTickTimer = %v, %v; want 60", timer, ok)
	}

	connect().Join("Hungry")
	servertest.UntilTicks(t, srv, 20, "a starvation bite within 20 ticks of the rejoin", func() bool {
		return srv.PlayerHealth("Hungry") < 20
	})
}
