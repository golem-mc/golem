package survival

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestPowderSnowLandingIsHeardByOthersAndHurtsNothing(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.ViewDistance = config.MinDistance
	cfg.SimulationDistance = config.MinDistance
	srv, c, _ := servertest.JoinAs(t, cfg, "Faller", servertest.OpsListing(t, "Faller"))
	watcher := servertest.DialServer(t, srv).Join("Watcher")
	servertest.HoldTicks(t, srv)
	srv.RunRconLine("setblock 0 64 0 powder_snow")
	for _, tc := range []struct {
		name  string
		x     float64
		drops []float64
		sound string
	}{
		{"centred big", 0.5, []float64{74.9, 69.9, 64.9}, "minecraft:entity.player.big_fall"},
		{"edge big", 1.05, []float64{74.9, 69.9, 64.9}, "minecraft:entity.player.big_fall"},
		{"centred small", 0.5, []float64{69.9, 64.9}, "minecraft:entity.player.small_fall"},
	} {
		c.ReadTicks(srv, 0, func(int32, []byte) bool { return false })
		watcher.ReadTicks(srv, 0, func(int32, []byte) bool { return false })
		for i, y := range tc.drops {
			c.MoveToGround(tc.x, y, 0.5, i == len(tc.drops)-1)
		}
		c.ExpectNoneWithinTicks(srv, 0, servertest.PacketIs(protocol.IDPlaySoundEffect, protocol.IDPlayDamageEvent, protocol.IDPlaySetHealth))
		var heard int
		watcher.ReadTicks(srv, 0, func(id int32, data []byte) bool {
			if id == protocol.IDPlaySoundEffect {
				if name, _, _, _, _, _, _ := servertest.ReadAmbient(t, data); name == tc.sound {
					heard++
				}
			}
			return false
		})
		if heard != 1 {
			t.Errorf("%s: watcher heard %s %d times, want once", tc.name, tc.sound, heard)
		}
	}
	if got := srv.StatValue("Faller", registry.StatCustom, "minecraft:fall_one_cm"); got != 0 {
		t.Errorf("fall_one_cm = %d after landing in powder snow, want 0", got)
	}
}
