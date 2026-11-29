package fluids

import (
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// A fluid tick booked outside the block-ticking ring waits, and runs once a
// teleport puts the player in range.
// vanilla: ServerChunkCache.tickChunks, LevelTicks.tick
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
	// Chunk 4 is in the view of four but past the block-ticking ring of three.
	servertest.Setblock(t, c, 70, 64, 8, "water")
	servertest.RunTicks(t, srv, 10)
	expectAirAt(t, srv, 71, 64, 8, "before the teleport")
	c.ChatCommand("tp @s 70 70 8")
	servertest.RunTicks(t, srv, 12)
	if name, _ := servertest.StateProps(srv.BlockAt(71, 64, 8)); name != "minecraft:water" {
		t.Fatalf("cell beside the source = %s after the player arrived, want water", name)
	}
}
