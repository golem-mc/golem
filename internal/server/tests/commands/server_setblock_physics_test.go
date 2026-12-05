package commands

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/registry"
)

func TestSetblockWakesThePhysics(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	srv, c := servertest.Dial(t, cfg, servertest.OpsListing(t, "Testificate"))
	c.Login("Testificate")
	c.Configure()
	c.SpawnedAt() // (0.5, 64, 0.5) in the flat world
	c.SkipJoin()

	sand, ok := registry.FindState("minecraft:sand", nil)
	if !ok {
		t.Fatal("the registry has no sand")
	}
	torch, ok := registry.FindState("minecraft:torch", nil)
	if !ok {
		t.Fatal("the registry has no torch")
	}

	c.ChatCommand("setblock 5 66 3 sand")
	servertest.AwaitBlockUpdate(t, c, 5, 66, 3, sand)
	servertest.UntilTicks(t, srv, 100, "block at (5, 64, 3)", func() bool { return srv.BlockAt(5, 64, 3) == sand })
	if got := srv.BlockAt(5, 66, 3); got != 0 {
		t.Errorf("block the sand fell from = %d, want 0 (air)", got)
	}

	c.ChatCommand("setblock 8 64 3 torch")
	servertest.AwaitBlockUpdate(t, c, 8, 64, 3, torch)
	c.ChatCommand("setblock 8 63 3 air")
	servertest.UntilTicks(t, srv, 100, "block at (8, 64, 3)", func() bool { return srv.BlockAt(8, 64, 3) == 0 })
	c.Disconnect()
}
