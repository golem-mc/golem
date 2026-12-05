package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

func TestAZombieInABoatReachesFromTheBoatsBox(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.GameMode = "creative"
	srv, _ := servertest.Join(t, cfg, "Watcher")
	servertest.HoldTicks(t, srv)
	srv.SetDayTime(18000)
	srv.RunLine("tp Watcher 0.5 64 14.5")
	srv.RunLine("fill -9 64 -9 9 70 9 barrier")
	srv.RunLine("fill -8 64 -8 8 70 8 air")
	srv.RunLine(`summon minecraft:oak_boat 0.5 64 0.5 {Passengers:[{id:"minecraft:zombie",PersistenceRequired:1b}]}`)
	noAI := nbt.Compound{"NoAI": nbt.Byte(1)}
	near := srv.SpawnMobTagged("minecraft:villager", 2.1, 64, 0.5, noAI)
	far := srv.SpawnMobTagged("minecraft:villager", -1.4, 64, 0.5, noAI)
	if near == 0 || far == 0 {
		t.Fatal("could not spawn the villagers")
	}
	servertest.RunTicks(t, srv, 60)
	if hp, ok := srv.MobHealth(near); !ok || hp >= 20 {
		t.Errorf("villager 1.6 blocks from the boat rider: health %v (found %v), want hurt", hp, ok)
	}
	if hp, ok := srv.MobHealth(far); !ok || hp != 20 {
		t.Errorf("villager 1.9 blocks from the boat rider: health %v (found %v), want 20", hp, ok)
	}
}
