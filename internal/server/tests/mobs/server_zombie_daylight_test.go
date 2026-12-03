package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// vanilla: Mob.isSunBurnTick, Entity.isInWaterOrRain
func TestZombieOverlappingWaterDoesNotBurnInDaylight(t *testing.T) {
	t.Parallel()
	cfg := servertest.HostileTestConfig()
	cfg.GameMode = "creative"
	srv, _ := servertest.Join(t, cfg, "Sunwatcher", func(s *server.Server) {
		servertest.FreezeUntilHeld(t, s)
	})
	servertest.HoldTicks(t, srv)
	srv.SetDayTime(6000)
	waterlogged, ok := registry.WithBool(registry.BlockLight.DefaultState(), registry.PropWaterlogged, true)
	if !ok {
		t.Fatal("waterlogged light state missing")
	}
	srv.SetBlock(5, 64, 4, waterlogged)
	const zombie = "minecraft:zombie"
	wet := srv.SpawnMobSeeded(zombie, 4.8, 64, 4.5, 3)
	dry := srv.SpawnMobSeeded(zombie, 8.8, 64, 4.5, 3)
	for _, id := range []int32{wet, dry} {
		if !srv.SetMobNoAI(id) {
			t.Fatalf("zombie %d did not spawn", id)
		}
		srv.SetMobBaby(id, false)
	}

	for range 200 {
		servertest.RunTicks(t, srv, 1)
		if x, y, z, ok := srv.MobPos(wet); !ok || x != 4.8 || y != 64 || z != 4.5 {
			t.Fatalf("wet zombie moved from the overlap: position (%v, %v, %v), present %v", x, y, z, ok)
		}
		if state := srv.BlockAt(4, 64, 4); state != registry.BlockAir.DefaultState() {
			t.Fatalf("wet zombie's feet cell changed to %v, want air", registry.BlockOf(state))
		}
		if srv.BlockAt(5, 64, 4) != waterlogged {
			t.Fatal("waterlogged block changed during the test")
		}
		if ticks := srv.MobFire(wet); ticks > 0 {
			t.Fatalf("zombie overlapping water caught fire for %d ticks", ticks)
		}
		if srv.MobFire(dry) > 0 {
			return
		}
	}
	t.Fatal("dry control zombie never caught fire in full daylight")
}
