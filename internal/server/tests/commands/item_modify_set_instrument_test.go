package commands

import (
	"fmt"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestItemModifySetInstrument(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	freeze := func(s *server.Server) { servertest.FreezeUntilHeld(t, s) }
	srv, _ := servertest.Join(t, cfg, "Setter", servertest.OpsListing(t, "Setter"), freeze)
	servertest.HoldTicks(t, srv)

	for i, tc := range []struct {
		item, options string
		want          []string
	}{
		{"goat_horn", `"minecraft:sing_goat_horn"`, []string{"minecraft:sing_goat_horn"}},
		{"goat_horn", `"#minecraft:screaming_goat_horns"`, []string{"minecraft:yearn_goat_horn", "minecraft:call_goat_horn", "minecraft:dream_goat_horn", "minecraft:admire_goat_horn"}},
		{"stone", `"minecraft:sing_goat_horn"`, []string{"minecraft:sing_goat_horn"}},
	} {
		t.Run(fmt.Sprintf("%d %s", i, tc.options), func(t *testing.T) {
			x := fmt.Sprint(2 * i)
			srv.RunLine("setblock " + x + " 63 1 minecraft:barrel")
			srv.RunLine("item replace block " + x + " 63 1 container.0 with minecraft:" + tc.item)
			srv.RunLine("item modify block " + x + " 63 1 container.0 {type:\"minecraft:set_instrument\",options:" + tc.options + "}")
			got := plainQuery(t, srv, "data get block "+x+" 63 1 Items[0].components", "commands.data.block.query")
			for _, w := range tc.want {
				if strings.Contains(got, `"minecraft:instrument": "`+w+`"`) {
					return
				}
			}
			t.Errorf("components = %s, want instrument in %v", got, tc.want)
		})
	}
}
