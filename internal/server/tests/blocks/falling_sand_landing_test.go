package blocks

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestSandLandsOnTheEighthTickLikeVanilla(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Builder", servertest.OpsListing(t, "Builder"))
	servertest.HoldTicks(t, srv)
	sand, _ := registry.FindState("minecraft:sand", nil)
	srv.RunRconLine("fill 3 -62 3 3 -58 3 air")
	srv.RunRconLine("setblock 3 -61 3 stone")
	srv.RunRconLine("setblock 3 -59 3 sand")
	landed := 0
	for tick := 1; tick <= 20 && landed == 0; tick++ {
		servertest.RunTicks(t, srv, 1)
		if srv.BlockAt(3, -60, 3) == sand {
			landed = tick
		}
	}
	if landed != 8 {
		t.Errorf("sand landed after %d ticks, want 8", landed)
	}
}
