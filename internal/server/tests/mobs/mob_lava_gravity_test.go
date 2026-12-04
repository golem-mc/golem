package mobs

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestMobSinksInShallowLavaWithReducedGravity(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher")
	servertest.HoldTicks(t, srv)
	srv.RunLine("fill 0 179 0 4 180 4 glass")
	srv.RunLine("fill 1 180 1 3 180 3 lava")
	srv.RunLine(`summon minecraft:iron_golem 2.5 180.65 2.5 {Tags:["low_gravity"]}`)
	id := c.AwaitSpawn(protocol.EntityTypeIronGolem).EntityID
	srv.RunLine("attribute @e[tag=low_gravity,limit=1] minecraft:gravity base set 0.01")

	servertest.RunTicks(t, srv, 1)
	_, vy, _, ok := srv.MobVelocity(id)
	if !ok {
		t.Fatal("iron golem disappeared")
	}
	// vanilla: LivingEntity.travelInLava, getFluidFallingAdjustedMovement
	const want = -0.003 - 0.01/4
	if math.Abs(vy-want) > 1e-9 {
		t.Errorf("first travel tick: vertical velocity = %.12g, want %.12g", vy, want)
	}
}
