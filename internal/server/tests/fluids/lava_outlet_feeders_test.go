package fluids

import (
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: FlowingFluid.getNewLiquid, LavaFluid.canConvertToSource
func TestLavaOutletLevels(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Actor",
		servertest.OpsListing(t, "Actor"), func(srv *server.Server) {
			servertest.FreezeUntilHeld(t, srv)
			srv.SetGameRuleValue("random_tick_speed", 0)
		})
	servertest.HoldTicks(t, srv)
	servertest.RunTicks(t, srv, 1)

	const (
		x, y     = 4, 64
		plainZ   = 2
		aboveZ   = 5
		twoOffZ  = 8
		twoOnZ   = 11
		sourceAt = "lava"
	)
	srv.SetGameRule("lava_source_conversion", false)
	servertest.Setblock(t, c, x, y, plainZ, sourceAt)
	servertest.Setblock(t, c, x, y, aboveZ, sourceAt)
	servertest.Setblock(t, c, x+1, y+1, aboveZ, sourceAt)
	for _, sx := range []int32{x, x + 2} {
		servertest.Setblock(t, c, sx, y, twoOffZ, sourceAt)
	}
	servertest.RunTicks(t, srv, 1)
	for _, sx := range []int32{x, x + 2} {
		servertest.Setblock(t, c, sx, y, twoOnZ, sourceAt)
	}

	assertLava := func(z int32, want, label string) {
		t.Helper()
		name, props := servertest.StateProps(srv.BlockAt(x+1, y, z))
		if name != "minecraft:lava" || props["level"] != want {
			t.Fatalf("%s: got %s %v, want lava[level=%s]", label, name, props, want)
		}
	}

	servertest.RunTicks(t, srv, 29)
	assertLava(plainZ, "2", "ordinary outlet")
	assertLava(aboveZ, "8", "outlet under a feeder")
	assertLava(twoOffZ, "2", "supported outlet, conversion off")

	srv.SetGameRule("lava_source_conversion", true)
	servertest.RunTicks(t, srv, 1)
	assertLava(twoOnZ, "0", "supported outlet, conversion on")
}
