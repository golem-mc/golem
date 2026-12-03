package entities

import (
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// An armor stand and a mannequin fall by the gravity attribute and obey
// Levitation and Slow Falling.
// vanilla: LivingEntity.getEffectiveGravity, LivingEntity.travelInAir
func TestStandAndMannequinGravityEffects(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"armor_stand", "mannequin"} {
		for _, tc := range []struct {
			name, setup string
			check       func(t *testing.T, start, end float64)
		}{
			{"levitation", `effect give @e[tag=s,limit=1] levitation 10 0`, func(t *testing.T, start, end float64) {
				if end <= start {
					t.Errorf("levitating %s went from %v to %v, want higher", kind, start, end)
				}
			}},
			{"slow_falling", `effect give @e[tag=s,limit=1] slow_falling 10 0`, func(t *testing.T, start, end float64) {
				// Velocity gains at most 0.01 a tick (about 1.7 blocks in 20 ticks)
				// where full gravity falls 13.
				if fall := start - end; fall > 2 {
					t.Errorf("slow-falling %s fell %v in 20 ticks", kind, fall)
				}
			}},
			{"zero_gravity", `attribute @e[tag=s,limit=1] minecraft:gravity base set 0`, func(t *testing.T, start, end float64) {
				if end != start {
					t.Errorf("%s with no gravity went from %v to %v", kind, start, end)
				}
			}},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				srv, _ := servertest.Join(t, mannequinConfig(), "Watcher")
				servertest.HoldTicks(t, srv)
				srv.RunLine(`summon ` + kind + ` 0.5 100 0.5 {Tags:[s]}`)
				srv.RunLine(tc.setup)
				y := func() float64 {
					fb := srv.RunLine(`data get entity @e[tag=s,limit=1] Pos[1]`)
					if len(fb) != 1 || len(fb[0].With) != 2 {
						t.Fatalf("querying Pos returned %v", fb)
					}
					v, err := strconv.ParseFloat(strings.TrimSuffix(fb[0].With[1].Plain(), "d"), 64)
					if err != nil {
						t.Fatal(err)
					}
					return v
				}
				start := y()
				servertest.RunTicks(t, srv, 20)
				tc.check(t, start, y())
			})
		}
	}
}
