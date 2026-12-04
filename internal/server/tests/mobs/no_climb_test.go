package mobs

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestHorsesDoNotClimbScaffolding(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = 2, 2
	srv, _ := servertest.Join(t, cfg, "Keeper", servertest.OpsListing(t, "Keeper"))
	servertest.HoldTicks(t, srv)
	srv.RunLine("forceload add 0 0")
	srv.RunLine("fill 0 99 0 8 99 0 stone")
	srv.RunLine("fill 0 100 0 8 101 0 scaffolding")
	for _, tc := range []struct {
		mob  string
		want float64
	}{{"horse", 0.6}, {"pig", 0.15}} {
		srv.RunLine("kill @e[type=!player]")
		srv.RunLine("summon minecraft:" + tc.mob + " 1.5 100 0.5 {NoAI:0b,PersistenceRequired:1b,Silent:1b,Motion:[0.6d,0d,0d],attributes:[{id:\"minecraft:movement_speed\",base:0d}]}")
		servertest.RunTicks(t, srv, 1)
		got := srv.RunLine("data get entity @e[type=" + tc.mob + ",limit=1] Pos[0]")
		if len(got) != 1 || len(got[0].With) < 2 {
			t.Fatalf("%s: %+v", tc.mob, got)
		}
		x, err := strconv.ParseFloat(strings.TrimSuffix(got[0].With[1].Plain(), "d"), 64)
		if err != nil || math.Abs(x-(1.5+tc.want)) > 0.001 {
			t.Errorf("%s x = %v, want %v", tc.mob, x, 1.5+tc.want)
		}
	}
}

func TestAHorseHittingAWallInScaffoldingIsNotLifted(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = 2, 2
	srv, _ := servertest.Join(t, cfg, "Keeper", servertest.OpsListing(t, "Keeper"))
	servertest.HoldTicks(t, srv)
	for _, line := range []string{
		"forceload add 0 0",
		"fill 10 99 8 15 99 12 stone",
		"setblock 14 100 10 scaffolding",
		"fill 15 100 8 15 102 12 stone",
		`summon minecraft:horse 13.9 100 10.5 {NoAI:0b,PersistenceRequired:1b,Silent:1b,Motion:[1d,0d,0d],attributes:[{id:"minecraft:movement_speed",base:0d}]}`,
	} {
		srv.RunLine(line)
	}
	var id int32
	for _, m := range srv.Mobs() {
		if m.Kind == "minecraft:horse" {
			id = m.ID
		}
	}
	if id == 0 {
		t.Fatal("the horse was not summoned")
	}
	servertest.RunTicks(t, srv, 1)
	for _, m := range srv.Mobs() {
		if m.ID == id && math.Floor(m.X) != 14 {
			t.Errorf("the horse is at X %.3f, want the scaffolding cell 14", m.X)
		}
	}
	_, vy, _, ok := srv.MobVelocity(id)
	if !ok {
		t.Fatal("the horse is gone")
	}
	if math.Abs(vy-(-0.0784)) > 1e-4 {
		t.Errorf("the horse has vertical velocity %.5f, want -0.07840", vy)
	}
}
