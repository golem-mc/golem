package mobs

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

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
	cases := []struct {
		tag, kind, extra string
		scale            string
		x, z             float64
		after            float64
	}{
		{"adult", "camel", "Age:0,", "1.5", 3.5, 3.5, 119.40625},
		{"baby", "camel", "Age:-24000,", "1.5", 11.5, 3.5, 120},
		{"sitting", "camel", "Age:0,LastPoseTick:-1L,", "1.5", 3.5, 11.5, 120},
		{"edited", "camel", "Age:0,LastPoseTick:1L,", "1.5", 11.5, 11.5, 119.2578125},
		{"vex", "vex", "", "2", 7.5, 7.5, 120},
	}
	for _, tc := range cases {
		srv.RunLine(fmt.Sprintf(`summon minecraft:%s %g 120 %g {%sNoAI:1b,NoGravity:1b,Tags:[%q],attributes:[{id:"minecraft:scale",base:%sd}]}`,
			tc.kind, tc.x, tc.z, tc.extra, tc.tag, tc.scale))
		if y := readY(tc.tag); y != 120 {
			t.Errorf("%s before its first tick: Y %v, want 120", tc.tag, y)
		}
	}
	srv.RunLine("attribute @e[tag=edited,limit=1] minecraft:scale base set 1.625")
	if y := readY("edited"); y != 120 {
		t.Errorf("edited after setting scale while held: Y %v, want 120", y)
	}
	servertest.RunTicks(t, srv, 1)
	for _, tc := range cases {
		if y := readY(tc.tag); y != tc.after {
			t.Errorf("%s after its first tick: Y %v, want %v", tc.tag, y, tc.after)
		}
	}
}
