package explosions

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestABlastWakesTheWaterBesideTheCrater(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Bystander")

	dirt := servertest.BlockState(t, "minecraft:dirt")
	water := servertest.BlockState(t, "minecraft:water")
	if !srv.SetBlock(6, 64, 0, water) || !srv.SetBlock(5, 64, 0, dirt) {
		t.Fatal("the world did not take the pool")
	}

	srv.SpawnTNT(3.5, 64, 0.5, 1)
	servertest.WaitFor(t, srv, 200, func() bool { return srv.BlockAt(5, 64, 0) != dirt })

	servertest.WaitFor(t, srv, 100, func() bool {
		name, _, _ := registry.BlockStateName(srv.BlockAt(5, 64, 0))
		return name == "minecraft:water"
	})
}
