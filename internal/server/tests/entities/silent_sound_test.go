package entities

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestSilentEntitiesKeepTheirEventSoundsQuiet(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, sound string
		ticks       int
		start       func(srv *server.Server, tag string)
	}{
		{"tnt_minecart", "minecraft:entity.tnt.primed", 5, func(srv *server.Server, tag string) {
			srv.RunLine("summon minecraft:tnt_minecart 8.5 64 8.5 " + tag)
			srv.RunLine("damage @e[type=minecraft:tnt_minecart,limit=1] 1 minecraft:on_fire")
		}},
		{"shulker_bullet", "minecraft:entity.shulker_bullet.hit", 10, func(srv *server.Server, tag string) {
			srv.RunLine("summon minecraft:shulker_bullet 8.5 70 8.5 " + withMotion(tag, "[0.0,-1.0,0.0]"))
		}},
		{"eye_of_ender", "minecraft:entity.ender_eye.death", 90, func(srv *server.Server, tag string) {
			srv.RunLine("summon minecraft:eye_of_ender 8.5 70 8.5 " + tag)
		}},
		{"trident", "minecraft:item.trident.hit", 10, func(srv *server.Server, tag string) {
			srv.SpawnMob("minecraft:cow", 12.5, 64, 8.5)
			srv.RunLine("summon minecraft:trident 8.5 64.5 8.5 " + withMotion(tag, "[1.0,0.0,0.0]"))
		}},
	} {
		for _, silent := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/silent=%v", tc.name, silent), func(t *testing.T) {
				t.Parallel()
				srv, c := servertest.Join(t, servertest.MobTestConfig(), "Listener", servertest.OpsListing(t, "Listener"))
				tag := "{}"
				if silent {
					tag = "{Silent:1b}"
				}
				tc.start(srv, tag)
				heard, _, _ := servertest.CollectSoundsTicks(c, srv, tc.ticks)
				got := 0
				for _, h := range heard {
					if h.Name == tc.sound {
						got++
					}
				}
				if want := !silent; (got > 0) != want {
					t.Errorf("%s played %d times, want it heard: %v", tc.sound, got, want)
				}
			})
		}
	}
}

func withMotion(tag, motion string) string {
	if tag == "{}" {
		return "{Motion:" + motion + "}"
	}
	return "{Silent:1b,Motion:" + motion + "}"
}
