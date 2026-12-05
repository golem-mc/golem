package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

func TestAZombieLandingInPowderSnowTakesNoFallDamageAndPlaysTheHostileFall(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.ViewDistance = config.MinDistance
	cfg.SimulationDistance = config.MinDistance
	srv, c, _ := servertest.JoinAs(t, cfg, "Watcher", servertest.OpsListing(t, "Watcher"))
	servertest.HoldTicks(t, srv)
	srv.SetDayTime(18000)
	srv.RunRconLine("setblock 4 63 4 stone")
	srv.RunRconLine("setblock 4 64 4 powder_snow")
	tag, err := nbt.ParseSNBT(`{attributes:[{id:"minecraft:movement_speed",base:0}],equipment:{head:{id:"minecraft:leather_helmet",count:1}}}`)
	if err != nil {
		t.Fatal(err)
	}
	zombie := srv.SpawnMobTagged("minecraft:zombie", 4.5, 72, 4.5, tag)
	if zombie == 0 {
		t.Fatal("the zombie was not summoned")
	}
	var bigFalls int
	c.ReadTicks(srv, 40, func(id int32, data []byte) bool {
		if id == protocol.IDPlaySoundEffect {
			name, _, _, _, _, _, _ := servertest.ReadAmbient(t, data)
			if name == "minecraft:entity.hostile.big_fall" {
				bigFalls++
			}
		}
		return false
	})
	if bigFalls != 1 {
		t.Errorf("heard %d hostile big_fall sounds, want 1", bigFalls)
	}
	if !srv.MobOnGround(zombie) {
		t.Error("zombie is not on the ground after 40 ticks")
	}
	if health, ok := srv.MobHealth(zombie); !ok || health != 20 {
		t.Errorf("zombie health %v (found %v) after 40 ticks, want 20", health, ok)
	}
}

func TestABurningZombieMeltsPowderSnowOnTheTickItLands(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.ViewDistance = config.MinDistance
	cfg.SimulationDistance = config.MinDistance
	srv, _, _ := servertest.JoinAs(t, cfg, "Watcher", servertest.OpsListing(t, "Watcher"))
	servertest.HoldTicks(t, srv)
	srv.SetDayTime(18000)
	srv.RunRconLine("setblock 10 63 5 stone")
	srv.RunRconLine("setblock 10 64 5 powder_snow")
	tag, err := nbt.ParseSNBT(`{Fire:100s,fall_distance:3.0d,Motion:[0.0d,-0.55d,0.0d],attributes:[{id:"minecraft:movement_speed",base:0}],equipment:{head:{id:"minecraft:leather_helmet",count:1}}}`)
	if err != nil {
		t.Fatal(err)
	}
	zombie := srv.SpawnMobTagged("minecraft:zombie", 10.5, 65.35, 5.5, tag)
	if zombie == 0 {
		t.Fatal("the zombie was not summoned")
	}
	servertest.RunTicks(t, srv, 1)
	if srv.BlockAt(10, 64, 5) != 0 {
		t.Error("the powder snow was still there after the burning zombie's first tick, want it melted")
	}
	if fire := srv.MobFireTicks(zombie); fire > 0 {
		t.Errorf("the zombie kept %d fire ticks, want it put out", fire)
	}
}
