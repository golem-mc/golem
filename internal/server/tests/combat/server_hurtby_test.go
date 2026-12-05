package combat

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestASkeletonArrowMakesAZombieRetaliate(t *testing.T) {
	t.Parallel()
	cfg := servertest.HostileTestConfig()
	cfg.GameMode = "creative"

	srv, connect := servertest.Start(t, cfg)
	srv.SetDayTime(18000) // midnight, whose dark is no daylight burn
	connect().Join("Watcher")

	skeletonID := srv.SpawnMob("minecraft:skeleton", 3.5, 64, 0.5)
	zombieID := srv.SpawnMob("minecraft:zombie", 6.0, 64, 0.5)

	if arrowID := srv.ShootMobArrowAt(skeletonID, zombieID); arrowID == 0 {
		t.Fatal("the skeleton's arrow was never laid in the world")
	}

	servertest.WaitForTicks(t, srv, 60, func() bool {
		return srv.MobTargetID(zombieID) == skeletonID
	})
}
