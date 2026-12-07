package entities

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestATeleportedArmorStandInFrostWalkerBootsFreezesTheWater(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Walker", servertest.OpsListing(t, "Walker"))
	servertest.HoldTicks(t, srv)
	water := servertest.BlockState(t, "minecraft:water")
	stone := servertest.BlockState(t, "minecraft:stone")
	for x := int32(0); x <= 12; x++ {
		srv.SetBlock(x, 63, 4, water)
		srv.SetBlock(x, 64, 4, servertest.BlockState(t, "minecraft:air"))
	}
	srv.SetBlock(1, 63, 4, stone)
	srv.SetBlock(2, 63, 4, stone)
	c.ChatCommand(`summon minecraft:armor_stand 1.5 64 4.5 {Tags:["t"],equipment:{feet:{id:"minecraft:leather_boots",count:1,components:{"minecraft:enchantments":{"minecraft:frost_walker":2}}}}}`)
	c.Settle()
	servertest.RunTicks(t, srv, 3)
	for x := 2; x <= 8; x++ {
		c.ChatCommand(fmt.Sprintf("tp @e[tag=t,limit=1] %d.5 64 4.5", x))
		c.Settle()
		servertest.RunTicks(t, srv, 1)
	}
	froze := false
	for x := int32(3); x <= 9; x++ {
		froze = froze || srv.BlockAt(x, 63, 4) != water
	}
	if !froze {
		t.Error("no water under the stand's path froze")
	}
}
