package entities

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// A mannequin or armor stand in a ladder column slides down at 0.15 a tick and
// forgets its fall.
// vanilla: LivingEntity.handleOnClimbable, LivingEntity.onClimbable
func TestStandBodiesSlideDownLadders(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, "Climber", servertest.OpsListing(t, "Climber"))
	servertest.HoldTicks(t, srv)
	srv.RunLine("forceload add 0 0")
	srv.RunLine("fill -2 99 -2 2 120 2 air")
	srv.RunLine("fill -1 99 -1 1 99 1 stone")
	srv.RunLine("fill 0 100 1 0 110 1 stone")
	srv.RunLine("fill 0 100 0 0 110 0 ladder[facing=north]")
	read := func(sel, path string) float64 {
		for _, text := range srv.RunLine("data get entity " + sel + " " + path) {
			if text.Translate == "commands.data.entity.query" && len(text.With) == 2 {
				v, _ := strconv.ParseFloat(strings.TrimRight(text.With[1].Plain(), "dfbs"), 64)
				return v
			}
		}
		return math.NaN()
	}
	for _, kind := range []string{"mannequin", "armor_stand"} {
		srv.RunLine("kill @e[type=minecraft:" + kind + "]")
		srv.RunLine("summon " + kind + " 0.5 110 0.5 {Tags:[top]}")
		servertest.RunTicks(t, srv, 20)
		if y := read("@e[type=minecraft:"+kind+",tag=top,limit=1]", "Pos[1]"); math.Abs(y-107.222) > 0.001 {
			t.Errorf("%s: Y after 20 ticks = %v, want 107.222", kind, y)
		}
	}
	srv.RunLine("kill @e[type=minecraft:mannequin]")
	srv.RunLine("summon mannequin 0.5 105 0.5 {Tags:[low]}")
	servertest.RunTicks(t, srv, 40)
	if y := read("@e[type=minecraft:mannequin,tag=low,limit=1]", "Pos[1]"); math.Abs(y-100) > 0.001 {
		t.Errorf("mannequin did not reach the floor: Y = %v", y)
	}
	if h := read("@e[type=minecraft:mannequin,tag=low,limit=1]", "Health"); h != 20 {
		t.Errorf("mannequin health = %v, want 20", h)
	}
	_ = c
}
