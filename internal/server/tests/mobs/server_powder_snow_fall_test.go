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
	srv.RunRconLine("setblock 4 64 4 powder_snow")
	tag, err := nbt.ParseSNBT(`{attributes:[{id:"minecraft:movement_speed",base:0}]}`)
	if err != nil {
		t.Fatal(err)
	}
	zombie := srv.SpawnMobTagged("minecraft:zombie", 4.5, 70, 4.5, tag)
	if zombie == 0 {
		t.Fatal("the zombie was not summoned")
	}
	landed := c.ReadTicks(srv, 40, func(id int32, data []byte) bool {
		if id != protocol.IDPlaySoundEffect {
			return false
		}
		name, _, _, _, _, _, _ := servertest.ReadAmbient(t, data)
		return name == "minecraft:entity.hostile.small_fall"
	})
	if !landed || !srv.MobOnGround(zombie) {
		t.Fatalf("hostile small_fall heard %v, on ground %v: the zombie never landed in powder snow", landed, srv.MobOnGround(zombie))
	}
	if health, ok := srv.MobHealth(zombie); !ok || health != 20 {
		t.Errorf("zombie health %v (found %v) after landing in powder snow, want 20", health, ok)
	}
}
