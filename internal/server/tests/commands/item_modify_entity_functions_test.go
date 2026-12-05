package commands

import (
	"fmt"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestItemModifyEntityFunctions(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	freeze := func(s *server.Server) { servertest.FreezeUntilHeld(t, s) }
	srv, _ := servertest.Join(t, cfg, "Setter", servertest.OpsListing(t, "Setter"), freeze)
	servertest.HoldTicks(t, srv)

	for i, tc := range []struct {
		holder, item, function, want string
	}{
		{"pig", "ominous_bottle", `{type:"set_ominous_bottle_amplifier",amplifier:2}`, `"minecraft:ominous_bottle_amplifier": 2`},
		{"pig", "stone", `{type:"set_ominous_bottle_amplifier",amplifier:2}`, `"minecraft:ominous_bottle_amplifier": 2`},
		{"armor_stand", "stone", `{type:"copy_name",source:"this"}`, `"minecraft:custom_name": "Bob"`},
		{"pig", "stone", `{type:"copy_name",source:"this"}`, `"minecraft:custom_name": "Bob"`},
		{"armor_stand", "stone", `{type:"copy_components",source:"this",include:["minecraft:custom_name"]}`, `"minecraft:custom_name": "Bob"`},
		{"pig", "stone", `{type:"copy_components",source:"this",include:["minecraft:custom_name"]}`, `"minecraft:custom_name": "Bob"`},
	} {
		t.Run(fmt.Sprintf("%d %s %s", i, tc.holder, tc.function), func(t *testing.T) {
			tag := fmt.Sprintf("h%d", i)
			srv.RunLine(fmt.Sprintf(`summon minecraft:%s %d 64 1 {CustomName:"Bob",NoAI:1b,Tags:["%s"]}`, tc.holder, 2*i, tag))
			srv.RunLine(fmt.Sprintf("item replace entity @e[tag=%s] weapon.mainhand with minecraft:%s", tag, tc.item))
			srv.RunLine(fmt.Sprintf("execute as @e[tag=%s] run item modify entity @s weapon.mainhand %s", tag, tc.function))
			got := plainQuery(t, srv, fmt.Sprintf("data get entity @e[tag=%s,limit=1] equipment.mainhand", tag), "commands.data.entity.query")
			if !strings.Contains(got, tc.want) {
				t.Errorf("mainhand = %s, want %s", got, tc.want)
			}
		})
	}
}
