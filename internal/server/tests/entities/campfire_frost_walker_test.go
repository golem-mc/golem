package entities

import (
	"fmt"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestFrostWalkerBootsProtectAMobAndAMannequinFromCampfires(t *testing.T) {
	t.Parallel()
	const boots = `equipment:{feet:{id:"minecraft:leather_boots",count:1,components:{"minecraft:enchantments":{"minecraft:frost_walker":2}}}}`
	for _, kind := range []string{"zombie", "mannequin"} {
		for _, block := range []string{"campfire", "soul_campfire"} {
			for _, worn := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%s/frost=%t", kind, block, worn), func(t *testing.T) {
					t.Parallel()
					srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
					servertest.HoldTicks(t, srv)
					srv.SetBlock(5, 64, 5, servertest.BlockState(t, "minecraft:"+block))
					c.ChatCommand("time set midnight")
					nbt := `{NoAI:1b,Tags:["camp"]`
					if worn {
						nbt += "," + boots
					}
					c.ChatCommand("summon minecraft:" + kind + " 5.5 64 5.5 " + nbt + "}")
					c.Settle()
					servertest.RunTicks(t, srv, 30)
					got := standCommandText(t, c, "data get entity @e[tag=camp,limit=1] Health", "commands.data.entity.query").With[1].Plain()
					if unhurt := strings.HasPrefix(got, "20"); unhurt != worn {
						t.Errorf("Health = %s with frost walker boots %t", got, worn)
					}
				})
			}
		}
	}
}
