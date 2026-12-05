package mobs

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestATurtleWithAnEggSwimsHomeAlongAChannel(t *testing.T) {
	t.Parallel()
	for seed := int64(1); seed <= 4; seed++ {
		t.Run(fmt.Sprintf("seed%d", seed), func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.BreedingPlayer(t, "survival", goatOp, "", 0, servertest.OpsListing(t, goatOp))
			servertest.HoldTicks(t, srv)
			c.ChatCommand("fill 2 63 -8 38 70 18 minecraft:stone")
			c.ChatCommand("fill 3 64 4 37 70 6 minecraft:air")
			c.ChatCommand("fill 3 63 4 29 63 6 minecraft:water")
			c.ChatCommand("fill 30 63 4 37 63 6 minecraft:sand")
			c.ReadTicks(srv, 2, func(int32, []byte) bool { return false })
			id := srv.SpawnMobSeeded("minecraft:turtle", 4.5, 63, 5.5, seed)
			uuid, _ := srv.MobUUID(id)
			c.ChatCommand("data merge entity " + uuid + " {has_egg:1b,home_pos:[I;35,64,5]}")
			c.ReadTicks(srv, 1, func(int32, []byte) bool { return false })
			servertest.UntilTicks(t, srv, 400, "the turtle at the end of the channel", func() bool {
				x, _, _, _ := srv.MobPos(id)
				return x >= 27
			})
		})
	}
}
