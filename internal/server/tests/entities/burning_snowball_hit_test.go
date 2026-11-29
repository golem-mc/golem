package entities

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// vanilla: TntBlock.onProjectileHit, CampfireBlock.onProjectileHit, Entity.isOnFire
func TestBurningSnowballReactsWithFireBlocks(t *testing.T) {
	for _, burning := range []bool{true, false} {
		t.Run(fmt.Sprintf("burning=%v", burning), func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Thrower", servertest.OpsListing(t, "Thrower"))
			servertest.HoldTicks(t, srv)
			tnt := registry.MustState("minecraft:tnt", nil)
			camp := registry.MustState("minecraft:campfire", map[string]string{"lit": "false"})
			srv.SetBlock(4, 64, 8, tnt)
			srv.SetBlock(8, 64, 8, camp)
			nbt := "{Motion:[0d,0d,1.0d]"
			if burning {
				nbt += ",Fire:200s"
			}
			nbt += "}"
			c.ChatCommand("summon minecraft:snowball 4.5 64.5 5.5 " + nbt)
			c.ChatCommand("summon minecraft:snowball 8.5 64.5 5.5 " + nbt)
			c.Settle()
			servertest.RunTicks(t, srv, 10)
			c.Settle()
			lit := registry.StateBool(srv.BlockAt(8, 64, 8), registry.PropLit)
			primed := srv.BlockAt(4, 64, 8) != tnt
			if lit != burning || primed != burning {
				t.Errorf("burning=%v: campfire lit=%v, tnt primed=%v", burning, lit, primed)
			}
		})
	}
}
