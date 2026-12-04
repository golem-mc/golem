package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestAZombieLandingInPowderSnowKeepsItsHealth(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, _, _ := servertest.JoinAs(t, cfg, "Watcher", servertest.OpsListing(t, "Watcher"))
	servertest.HoldTicks(t, srv)
	srv.RunRconLine("setblock 4 64 4 powder_snow")
	srv.RunRconLine(`summon zombie 4.5 73 4.5 {Tags:["pz"],NoAI:0b,attributes:[{id:"minecraft:movement_speed",base:0}],ArmorItems:[{},{},{},{id:"minecraft:leather_helmet",count:1}]}`)
	servertest.RunTicks(t, srv, 40)
	if got := srv.RunRconLine("data get entity @e[tag=pz,limit=1] Health"); len(got) != 1 || got[0].With[1].Plain() != "20.0f" {
		t.Fatalf("zombie health after landing in powder snow: %v", got)
	}
}
