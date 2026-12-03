package entities

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: LivingEntity.getEffectiveGravity, LivingEntity.travelInAir
func TestStandAndMannequinGravityEffects(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, mannequinConfig(), "Watcher")
	servertest.HoldTicks(t, srv)

	read := func(t *testing.T, target, path string) float64 {
		t.Helper()
		fb := srv.RunLine("data get entity " + target + " " + path)
		if len(fb) != 1 || fb[0].Translate != "commands.data.entity.query" || len(fb[0].With) != 2 {
			t.Fatalf("querying %s on %s returned %v", path, target, fb)
		}
		v, err := strconv.ParseFloat(strings.TrimSuffix(fb[0].With[1].Plain(), "d"), 64)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	const startY = 140
	const bankedFall = 0.75
	cases := []struct {
		name, setup     string
		rise, tolerance float64
		checkFall       bool
		maxStepFall     float64
	}{
		{"levitation", "effect give %s levitation 10 0", 0.699, 0.01, true, 0},
		// The vanilla playtest measured a 1.656-block drop in 20 ticks.
		{"slow_falling", "effect give %s slow_falling 10 0", -1.656, 0.01, true, 0.2},
		{"zero_gravity", "attribute %s minecraft:gravity base set 0", 0, 0, false, 0},
	}
	kinds := []string{"armor_stand", "mannequin"}
	for row, kind := range kinds {
		for col, tc := range cases {
			tag := kind + "_" + tc.name
			target := "@e[tag=" + tag + ",limit=1]"
			data := "Tags:[" + tag + "]"
			if kind == "mannequin" && tc.checkFall {
				data += fmt.Sprintf(",fall_distance:%vd", bankedFall)
			}
			srv.RunLine(fmt.Sprintf("summon %s %.1f %d %.1f {%s}", kind, 2.5+3*float64(col), startY, 2.5+3*float64(row), data))
			srv.RunLine(fmt.Sprintf(tc.setup, target))
			if kind == "mannequin" && tc.checkFall {
				if got := read(t, target, "fall_distance"); got != bankedFall {
					t.Fatalf("%s started with fall distance %v, want %v", tag, got, bankedFall)
				}
			}
		}
	}

	servertest.RunTicks(t, srv, 20)
	for _, kind := range kinds {
		for _, tc := range cases {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				target := "@e[tag=" + kind + "_" + tc.name + ",limit=1]"
				if got := read(t, target, "Pos[1]") - startY; math.Abs(got-tc.rise) > tc.tolerance {
					t.Errorf("vertical displacement in 20 ticks = %v, want %v ± %v", got, tc.rise, tc.tolerance)
				}
				if kind == "mannequin" && tc.checkFall {
					// Travel can bank only the current tick's descent after the reset.
					if got := read(t, target, "fall_distance"); got < 0 || got > tc.maxStepFall {
						t.Errorf("fall distance = %v, want 0 through %v", got, tc.maxStepFall)
					}
				}
			})
		}
	}
}
