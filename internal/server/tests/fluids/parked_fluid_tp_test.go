package fluids

import (
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestPlayerTeleportingNextToAParkedFluidTickLetsItFlow(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.SimulationDistance = 2
	srv, c := servertest.Join(t, cfg, "Actor", servertest.OpsListing(t, "Actor"), func(srv *server.Server) {
		servertest.FreezeUntilHeld(t, srv)
		srv.SetGameRuleValue("random_tick_speed", 0)
	})
	servertest.HoldTicks(t, srv)
	servertest.RunTicks(t, srv, 1)
	servertest.Setblock(t, c, 70, 64, 8, "water")
	servertest.RunTicks(t, srv, 10)
	expectAirAt(t, srv, 71, 64, 8, "before the teleport")
	c.ChatCommand("tp @s 70 70 8")
	flowed := func() bool {
		name, _ := servertest.StateProps(srv.BlockAt(71, 64, 8))
		return name == "minecraft:water"
	}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		if flowed() {
			return
		}
		servertest.RunTicks(t, srv, 1)
	}
	t.Fatal("water beside the source did not appear after the player arrived")
}
