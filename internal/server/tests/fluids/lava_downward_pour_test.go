package fluids

import (
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: FlowingFluid.getNewLiquid, LavaFluid.canConvertToSource
func TestSupportedDownwardLavaPourRespectsSourceConversion(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Actor",
		servertest.OpsListing(t, "Actor"), func(srv *server.Server) {
			servertest.FreezeUntilHeld(t, srv)
			srv.SetGameRuleValue("random_tick_speed", 0)
		})
	servertest.HoldTicks(t, srv)
	servertest.RunTicks(t, srv, 1)

	const (
		offX = 4
		onX  = 12
		y    = 64
		z    = 4
	)
	// The harness flat world has stone at y=63, supporting both landing cells.
	for _, x := range []int32{offX, onX} {
		if name, _ := servertest.StateProps(srv.BlockAt(x, y-1, z)); name != "minecraft:stone" {
			t.Fatalf("floor at (%d,%d,%d) = %s, want minecraft:stone", x, y-1, z, name)
		}
	}

	// Stagger the upper sources by one tick and place the side sources one tick
	// later so each landing cell pours before its side sources spread.
	srv.SetGameRule("lava_source_conversion", false)
	servertest.Setblock(t, c, offX, y+1, z, "lava")
	servertest.RunTicks(t, srv, 1)
	servertest.Setblock(t, c, onX, y+1, z, "lava")
	servertest.RunTicks(t, srv, 1)
	for _, x := range []int32{offX - 1, offX + 1, onX - 1, onX + 1} {
		servertest.Setblock(t, c, x, y, z, "lava")
	}

	assertLavaLevel := func(x int32, want string, label string) {
		t.Helper()
		name, props := servertest.StateProps(srv.BlockAt(x, y, z))
		if name != "minecraft:lava" || props["level"] != want {
			t.Fatalf("%s: got %s %v, want lava[level=%s]", label, name, props, want)
		}
	}

	servertest.RunTicks(t, srv, 27)
	expectAirAt(t, srv, offX, y, z, "before first pour")
	expectAirAt(t, srv, onX, y, z, "before second pour")

	servertest.RunTicks(t, srv, 1)
	assertLavaLevel(offX, "8", "lava_source_conversion=false")
	expectAirAt(t, srv, onX, y, z, "before second pour tick")

	srv.SetGameRule("lava_source_conversion", true)
	servertest.RunTicks(t, srv, 1)
	assertLavaLevel(onX, "0", "lava_source_conversion=true")
}
