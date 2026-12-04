package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestAZombieLandingInPowderSnowTakesNoFallDamageAndPlaysTheHostileFall(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, c, _ := servertest.JoinAs(t, cfg, "Watcher", servertest.OpsListing(t, "Watcher"))
	servertest.HoldTicks(t, srv)
	srv.RunRconLine("setblock 4 64 4 powder_snow")
	srv.RunRconLine(`summon zombie 4.5 70 4.5 {NoAI:0b,attributes:[{id:"minecraft:movement_speed",base:0}]}`)
	var fell bool
	landed := c.ReadTicks(srv, 40, func(id int32, data []byte) bool {
		r := protocol.NewReader(data)
		switch id {
		case protocol.IDPlayDamageEvent:
			r.ReadVarInt()
			if registry.DamageType(r.ReadVarInt()-1) == registry.DamageTypeFall {
				t.Error("the zombie took fall damage landing in powder snow")
			}
		case protocol.IDPlaySoundEffect:
			name, _, _, _, _, _, _ := servertest.ReadAmbient(t, data)
			fell = name == "minecraft:entity.hostile.small_fall"
		}
		return fell
	})
	if !landed {
		t.Fatal("no hostile small_fall sound: the zombie never landed in powder snow")
	}
}
