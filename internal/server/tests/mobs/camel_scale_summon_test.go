package mobs

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: Entity.refreshDimensions, Entity.fudgePositionAfterSizeChange keep
// the old centre as a loaded scale attribute grows an adult's box, on the
// mob's first tick: 120 + 2.375/2 - 3.5625/2 = 119.40625. A baby's box was
// refreshed with the scale at load, and a vex holds noPhysics, so both stay.
func TestASummonedScaledMobRefreshesOnItsFirstTick(t *testing.T) {
	t.Parallel()
	const name = "CamelScale"
	srv, c, _ := servertest.JoinAs(t, goatRotationConfig(), name, servertest.OpsListing(t, name))
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)
	readY := func(tag string) float64 {
		t.Helper()
		var got string
		for _, text := range srv.RunLine("data get entity @e[tag=" + tag + ",limit=1] Pos[1]") {
			if text.Translate == "commands.data.entity.query" && len(text.With) == 2 {
				got = text.With[1].Plain()
			}
		}
		y, err := strconv.ParseFloat(strings.TrimSuffix(got, "d"), 64)
		if err != nil {
			t.Fatalf("%s: Pos[1] = %q", tag, got)
		}
		return y
	}
	for i, tc := range []struct {
		tag, kind, extra string
		scale            string
		before, after    float64
	}{
		{"adult", "camel", "Age:0,", "1.5", 120, 119.40625},
		{"baby", "camel", "Age:-24000,", "1.5", 120, 120},
		{"vex", "vex", "", "2", 120, 120},
	} {
		srv.RunLine("summon minecraft:" + tc.kind + " " + strconv.Itoa(4+i*8) + ".5 120 0.5 {" + tc.extra + "NoAI:1b,NoGravity:1b,Tags:[\"" + tc.tag +
			"\"],attributes:[{id:\"minecraft:scale\",base:" + tc.scale + "d}]}")
		if y := readY(tc.tag); y != tc.before {
			t.Errorf("%s before its first tick: Y %v, want %v", tc.tag, y, tc.before)
		}
		servertest.RunTicks(t, srv, 1)
		if y := readY(tc.tag); math.Abs(y-tc.after) > 1e-9 {
			t.Errorf("%s after its first tick: Y %v, want %v", tc.tag, y, tc.after)
		}
	}
}
