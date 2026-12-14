package entities

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestRiderSeatOnBoatCartAndInteraction(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.HostileTestConfig(), "Rider", servertest.OpsListing(t, "Rider"))
	servertest.HoldTicks(t, srv)
	const y = -58.0
	cases := []struct {
		vehicle, extra, rider, rest string
		wantY                       float64
	}{
		{"oak_boat", "", "text_display", "", y + 0.1875},
		{"minecart", "", "text_display", "", y + 0.1875},
		{"minecart", "", "marker", "", y + 0.1875},
		{"minecart", "", "villager", `NoAI:1b,`, y},
		{"minecart", "", "wandering_trader", `NoAI:1b,`, y},
		{"minecart", "", "pig", `NoAI:1b,`, y + 0.1875},
		{"interaction", "", "text_display", "", y},
		{"interaction", "", "marker", "", y},
		{"interaction", "", "villager", `NoAI:1b,`, y},
		{"interaction", "width:2f,height:3f,", "text_display", "", y + 3},
		{"horse", "NoAI:1b,Age:-24000,", "text_display", "", y + 1.0325},
	}
	for i, tc := range cases {
		tag := "seat" + strconv.Itoa(i)
		pos := " " + strconv.Itoa(i*4) + " " + strconv.FormatFloat(y, 'f', -1, 64) + " 0 "
		srv.RunLine("summon minecraft:" + tc.vehicle + pos + `{` + tc.extra + `NoGravity:1b,Tags:["v` + tag + `"]}`)
		srv.RunLine("summon minecraft:" + tc.rider + pos + `{` + tc.rest + `NoGravity:1b,Tags:["` + tag + `"]}`)
		srv.RunLine("ride @e[tag=" + tag + ",limit=1] mount @e[tag=v" + tag + ",limit=1]")
	}
	servertest.RunTicks(t, srv, 5)
	entityY := func(selector string) (float64, string) {
		var got string
		for _, text := range srv.RunLine("data get entity " + selector + " Pos[1]") {
			if text.Translate == "commands.data.entity.query" && len(text.With) == 2 {
				got = text.With[1].Plain()
			}
		}
		gy, err := strconv.ParseFloat(strings.TrimSuffix(got, "d"), 64)
		if err != nil {
			t.Fatalf("%s: Pos[1] = %q: %v", selector, got, err)
		}
		return gy, got
	}
	for i, tc := range cases {
		tag := "seat" + strconv.Itoa(i)
		gy, got := entityY("@e[tag=" + tag + ",limit=1]")
		if math.Abs(gy-tc.wantY) > 1e-4 {
			t.Errorf("%s on %s: y = %q, want %v", tc.rider, tc.vehicle, got, tc.wantY)
		}
	}

	srv.RunLine(`summon minecraft:interaction 0 65 0 {Tags:["vreset"],Passengers:[{id:"minecraft:text_display",Tags:["reset"]}]}`)
	for _, step := range []struct {
		name, cmd string
		wantY     float64
	}{
		{"fresh default", "", 65},
		{"merge default", `data merge entity @e[tag=vreset,limit=1] {height:1f}`, 65},
		{"set height 3f", `data merge entity @e[tag=vreset,limit=1] {height:3f}`, 68},
		{"reset height 1f", `data merge entity @e[tag=vreset,limit=1] {height:1f}`, 66},
	} {
		if step.cmd != "" {
			srv.RunLine(step.cmd)
		}
		servertest.RunTicks(t, srv, 1)
		gy, got := entityY("@e[tag=reset,limit=1]")
		if math.Abs(gy-step.wantY) > 1e-4 {
			t.Errorf("interaction %s: y = %q, want %v", step.name, got, step.wantY)
		}
	}
}
