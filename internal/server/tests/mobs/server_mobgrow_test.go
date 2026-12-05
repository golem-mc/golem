package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestAChickGrowsUpBesideAFence(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		summonNotice bool
		grow         func(srv *server.Server, c *servertest.Client, chick servertest.SpawnedMob)
		checkReach   bool
	}{
		{"on the next mob tick", false, func(srv *server.Server, c *servertest.Client, chick servertest.SpawnedMob) {
			srv.TickMobs(1)
		}, true},
		{"merging the grown age", true, func(srv *server.Server, c *servertest.Client, chick servertest.SpawnedMob) {
			c.ChatCommand("data merge entity @e[type=minecraft:chicken,limit=1] {Age:0}")
			c.ExpectCommandFeedbackText("commands.data.entity.modified",
				servertest.EntityDisplayComponent("minecraft:chicken", "entity.minecraft.chicken", chick.Uuid))
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.BreedingPlayer(t, "survival", "Grower", "", 0, servertest.OpsListing(t, "Grower"))
			srv.StopTick()
			srv.SetBlock(1, 64, 0, servertest.MustState(t, "minecraft:oak_fence", nil))
			c.ChatCommand(`summon minecraft:chicken 1.22 64 0.5 {Age:-1,NoAI:1b}`)
			chick := c.ExpectMobSpawn(protocol.EntityTypeChicken)
			if !chick.Baby {
				t.Fatal("the summoned chick is not a baby, want the age read to make it one")
			}
			if srv.MobBoxBlocked(chick.EntityID) {
				t.Fatal("the baby chick's box already crosses the fence, want it clear")
			}
			if tt.summonNotice {
				c.ExpectCommandFeedbackText("commands.summon.success",
					servertest.EntityDisplayComponent("minecraft:chicken", "entity.minecraft.chicken", chick.Uuid))
			}
			tt.grow(srv, c, chick)
			m, ok := mobWithID(srv, chick.EntityID)
			if !ok {
				t.Fatal("the chick is not in the world any more")
			}
			if m.Baby {
				t.Fatalf("the chick's age = %d, want it grown", m.Age)
			}
			if srv.MobBoxBlocked(chick.EntityID) {
				t.Errorf("the grown chicken's box crosses a block at x=%v", m.X)
			}
			if tt.checkReach && m.X+0.2 > 1.375+1e-6 {
				t.Errorf("the grown chicken reaches x=%v, past the fence's near face at 1.375", m.X+0.2)
			}
		})
	}
}
