package mobs

import (
	"github.com/golem-mc/golem/internal/server/servertest"

	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
)

func burningZombieBlow(t *testing.T, kind string, held protocol.ItemStack, burning bool) int {
	t.Helper()
	srv, connect := servertest.Start(t, servertest.HostileTestConfig())
	srv.SetDifficulty(rules.DifficultyHard)
	srv.SetDayTime(72*24000 + 18000)
	c := connect().Join("Target")
	servertest.HoldTicks(t, srv)

	id := srv.SpawnMob(kind, 4.5, 64, 4.5)
	srv.SetMobHand(id, held)
	if burning {
		srv.SetMobFire(id, 1000)
	}
	hit := false
	pumpTicks(c, srv, 400, servertest.HostileSkip, func(pid int32, data []byte) bool {
		if pid == protocol.IDPlaySetHealth {
			if h := servertest.ExpectHealthReport(c, data); h.Health < 20 {
				hit = true
				return true
			}
		}
		return false
	})
	if !hit {
		t.Fatal("the mob never landed a blow")
	}
	return srv.PlayerFire("Target")
}

func TestABurningZombieSetsItsTargetAlight(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"minecraft:zombie", "minecraft:husk"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			if fire := burningZombieBlow(t, kind, protocol.ItemStack{}, true); fire <= 0 {
				t.Error("a burning empty-handed blow left the player not burning")
			}
		})
	}
	t.Run("armed", func(t *testing.T) {
		t.Parallel()
		sword := protocol.ItemStack{ItemID: servertest.MustItem("minecraft:iron_sword"), Count: 1}
		if fire := burningZombieBlow(t, "minecraft:zombie", sword, true); fire > 0 {
			t.Errorf("an armed zombie's blow burnt the player for %d ticks", fire)
		}
	})
	t.Run("cold", func(t *testing.T) {
		t.Parallel()
		if fire := burningZombieBlow(t, "minecraft:zombie", protocol.ItemStack{}, false); fire > 0 {
			t.Errorf("a zombie not on fire burnt the player for %d ticks", fire)
		}
	})
}
