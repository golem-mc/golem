package entities

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// vanilla: TntBlock.onProjectileHit, CampfireBlock.onProjectileHit, Entity.isOnFire
func TestBurningProjectileReactsWithFireBlocks(t *testing.T) {
	for _, kind := range []string{"snowball", "firework_rocket"} {
		for _, burning := range []bool{true, false} {
			testBurningProjectile(t, kind, burning)
		}
	}
}

func testBurningProjectile(t *testing.T, kind string, burning bool) {
	{
		t.Run(fmt.Sprintf("%s/burning=%v", kind, burning), func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Thrower", servertest.OpsListing(t, "Thrower"))
			servertest.HoldTicks(t, srv)
			tnt := registry.MustState("minecraft:tnt", nil)
			camp := registry.MustState("minecraft:campfire", map[string]string{"lit": "false"})
			srv.SetBlock(4, 64, 8, tnt)
			candle := registry.MustState("minecraft:candle", map[string]string{"lit": "false"})
			srv.SetBlock(8, 64, 8, camp)
			srv.SetBlock(12, 64, 8, candle)
			nbt := "{Motion:[0d,0d,1.0d],LifeTime:100"
			if burning {
				nbt += ",Fire:200s"
			}
			nbt += "}"
			for _, x := range []string{"4.5", "8.5", "12.5"} {
				c.ChatCommand("summon minecraft:" + kind + " " + x + " 64.2 5.5 " + nbt)
			}
			c.Settle()
			servertest.RunTicks(t, srv, 10)
			c.Settle()
			lit := registry.StateBool(srv.BlockAt(8, 64, 8), registry.PropLit)
			primed := srv.BlockAt(4, 64, 8) != tnt
			candleLit := registry.StateBool(srv.BlockAt(12, 64, 8), registry.PropLit)
			if lit != burning || primed != burning || candleLit != burning {
				t.Errorf("burning=%v: campfire lit=%v, tnt primed=%v, candle lit=%v", burning, lit, primed, candleLit)
			}
		})
	}
}
