package entities

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// TestRiderSeatOnFoal: a display rides a foal at the horse's height minus
// 0.125, times the 0.7 body scale.
// vanilla: Horse.BABY_DIMENSIONS
func TestRiderSeatOnFoal(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.HostileTestConfig(), "Rider", servertest.OpsListing(t, "Rider"))
	servertest.HoldTicks(t, srv)
	const y = -58.0
	srv.RunLine(`summon minecraft:horse 0 -58 0 {NoAI:1b,NoGravity:1b,Age:-24000,Tags:["foal"]}`)
	srv.RunLine(`summon minecraft:text_display 0 -58 0 {NoGravity:1b,Tags:["rider"]}`)
	srv.RunLine("ride @e[tag=rider,limit=1] mount @e[tag=foal,limit=1]")
	servertest.RunTicks(t, srv, 5)
	var got string
	for _, text := range srv.RunLine("data get entity @e[tag=rider,limit=1] Pos[1]") {
		if text.Translate == "commands.data.entity.query" && len(text.With) == 2 {
			got = text.With[1].Plain()
		}
	}
	gy, err := strconv.ParseFloat(strings.TrimSuffix(got, "d"), 64)
	if want := y + 1.0325; err != nil || math.Abs(gy-want) > 1e-4 {
		t.Errorf("y = %q, want %v", got, want)
	}
}
