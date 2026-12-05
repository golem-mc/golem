package commands

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestItemModifySetComponentsAppliesEveryComponent(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	freeze := func(s *server.Server) { servertest.FreezeUntilHeld(t, s) }
	srv, _ := servertest.Join(t, cfg, "Setter", servertest.OpsListing(t, "Setter"), freeze)
	servertest.HoldTicks(t, srv)

	for i, tc := range []struct{ item, components, want string }{
		{"stone", `{"minecraft:max_stack_size":5}`, `{"minecraft:max_stack_size": 5}`},
		{"stone", `{"minecraft:rarity":"epic"}`, `{"minecraft:rarity": "epic"}`},
		{"stone", `{"minecraft:glider":{}}`, `{"minecraft:glider": {}}`},
		{"stone", `{"minecraft:custom_name":"hey"}`, `{"minecraft:custom_name": "hey"}`},
		{"stone", `{max_stack_size:5,"!minecraft:item_name":{}}`, `{"minecraft:max_stack_size": 5, "!minecraft:item_name": {}}`},
		{"compass", `{lodestone_tracker:{tracked:false}}`, `{"minecraft:lodestone_tracker": {tracked: 0b}}`},
	} {
		t.Run(fmt.Sprintf("%d %s", i, tc.components), func(t *testing.T) {
			x := fmt.Sprint(2 * i)
			srv.RunLine("setblock " + x + " 63 1 minecraft:barrel")
			srv.RunLine("item replace block " + x + " 63 1 container.0 with minecraft:" + tc.item)
			srv.RunLine("item modify block " + x + " 63 1 container.0 {type:\"minecraft:set_components\",components:" + tc.components + "}")
			got := plainQuery(t, srv, "data get block "+x+" 63 1 Items[0].components", "commands.data.block.query")
			if got != tc.want {
				t.Errorf("%s = %s, want %s", tc.components, got, tc.want)
			}
		})
	}
}
