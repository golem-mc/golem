package entities

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// TestNeverOnFireProjectilesDouseSilently: a shulker bullet and a wither skull
// with a positive Fire counter lose it in water without the extinguish sound,
// while a small fireball, which is on fire, plays it.
// vanilla: Entity.playEntityOnFireExtinguishedSound, ShulkerBullet.isOnFire, WitherSkull.isOnFire
func TestNeverOnFireProjectilesDouseSilently(t *testing.T) {
	t.Parallel()
	cases := []struct {
		kind  string
		sound int
		fire  string // the fireball lights itself again each tick
	}{
		{"shulker_bullet", 0, "0s"},
		{"wither_skull", 0, "0s"},
		{"small_fireball", 1, "20s"},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Tester", servertest.OpsListing(t, "Tester"))
			servertest.HoldTicks(t, srv)
			c.ChatCommand("fill 3 64 3 3 66 3 water")
			c.ChatCommand(fmt.Sprintf("summon %s 3.5 65 3.5 {Fire:50s,NoGravity:1b,Motion:[0d,0d,0d],Tags:[\"p\"]}", tc.kind))
			c.Settle()
			heard, _, _ := servertest.CollectSoundsTicks(c, srv, 1)
			n := 0
			for _, s := range heard {
				if s.Name == "minecraft:entity.generic.extinguish_fire" {
					n++
				}
			}
			if (n > 0) != (tc.sound > 0) {
				t.Errorf("%s: %d extinguish sounds, want %d", tc.kind, n, tc.sound)
			}
			if fire := ticksFrozenOfPath(t, c, "@e[tag=p,limit=1]", "Fire"); fire != tc.fire {
				t.Errorf("%s Fire = %q, want %s", tc.kind, fire, tc.fire)
			}
		})
	}
}

func ticksFrozenOfPath(t *testing.T, c *servertest.Client, selector, path string) string {
	t.Helper()
	c.ChatCommand("data get entity " + selector + " " + path)
	line := servertest.FeedbackComponent(t, c)
	if len(line.With) != 2 {
		return ""
	}
	return line.With[1].Plain()
}
