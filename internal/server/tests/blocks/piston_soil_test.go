package blocks

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestPistonPushedSoilUnderASolidBlockTurnsToDirt(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, _, _ := servertest.JoinAs(t, cfg, "Pusher", servertest.OpsListing(t, "Pusher"))
	servertest.HoldTicks(t, srv)
	for i, soil := range []string{"farmland", "dirt_path"} {
		for j, piston := range []string{"sticky_piston", "piston"} {
			z := int32(2 + 2*(i*2+j))
			for _, above := range []string{"oak_leaves", "stone"} {
				line := func(f string, a ...any) { srv.RunRconLine(fmt.Sprintf(f, a...)) }
				line("fill 8 63 %d 14 66 %d air", z, z)
				line("setblock 10 63 %d %s[facing=east]", z, piston)
				line("setblock 11 63 %d %s", z, soil)
				line("setblock 12 64 %d %s", z, above)
				line("setblock 9 63 %d redstone_block", z)
				servertest.RunTicks(t, srv, 20)
				if got := servertest.CropsNameOf(t, srv.BlockAt(12, 63, z)); got != "minecraft:dirt" {
					t.Errorf("%s pushed by %s under %s = %s, want minecraft:dirt", soil, piston, above, got)
				}
			}
		}
	}
}
