package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestAWanderingTraderNeverLoadsANegativeAge(t *testing.T) {
	t.Parallel()
	const name = "Trader"
	srv, c, _ := servertest.JoinAs(t, goatRotationConfig(), name, servertest.OpsListing(t, name))
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)
	for _, tc := range []struct{ age, want string }{{"-24000", "0"}, {"100", "100"}} {
		srv.RunLine(`kill @e[type=minecraft:wandering_trader]`)
		srv.RunLine(`summon minecraft:wandering_trader 2.5 64 0.5 {NoAI:1b,Age:` + tc.age + `}`)
		if tc.want == "0" {
			if trader := c.ExpectMobSpawn(protocol.EntityTypeWanderingTrader); trader.Baby {
				t.Error("the summoned trader is a baby")
			}
		}
		var got string
		for _, text := range srv.RunLine("data get entity @e[type=minecraft:wandering_trader,limit=1] Age") {
			if text.Translate == "commands.data.entity.query" && len(text.With) == 2 {
				got = text.With[1].Plain()
			}
		}
		if got != tc.want {
			t.Errorf("Age:%s loads as %q, want %q", tc.age, got, tc.want)
		}
	}
}
