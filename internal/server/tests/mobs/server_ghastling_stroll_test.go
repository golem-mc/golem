package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: HappyGhastAi.initIdleActivity, RandomStroll.getTargetFlyPos, AirAndWaterRandomPos.getPos
func TestGhastlingStrollRespectsHome(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.HostileTestConfig(), "Ghastkeeper")
	servertest.HoldTicks(t, srv)
	srv.SetSpawning(false)

	spawn := func(z float64, homeZ int32) int32 {
		t.Helper()
		id := srv.SpawnMobSeeded("minecraft:happy_ghast", 8.5, 96, z, 1)
		srv.SetMobBaby(id, true)
		if !srv.RestrictMob(id, 8, 96, homeZ, 32) {
			t.Fatal("could not set the ghastling's home")
		}
		c.ExpectMobSpawn(protocol.EntityTypeHappyGhast)
		return id
	}
	forward := spawn(0.5, 0)
	// This south-facing ghastling is 38 blocks south of home. The restriction
	// still applies, and the five-block home bias can't bring any forward draw inside.
	rejected := spawn(12.5, -26)

	servertest.RunTicks(t, srv, 1)
	if _, _, z, ok := srv.MobPos(forward); !ok || z <= 0.5 {
		t.Errorf("the idle ghastling at home reached z=%v (present %t), want a step south", z, ok)
	}
	servertest.RunTicks(t, srv, 15)
	if x, y, z, ok := srv.MobPos(rejected); !ok || x != 8.5 || y != 96 || z != 12.5 {
		t.Errorf("the idle ghastling with every draw rejected reached (%v, %v, %v) (present %t), want (8.5, 96, 12.5)", x, y, z, ok)
	}
}
