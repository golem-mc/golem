package commands

import (
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestPlaceFeatureRunsPlaceHooks(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelType = "minecraft:flat"
	srv, _ := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"),
		func(s *server.Server) { servertest.FreezeUntilHeld(t, s) })
	servertest.HoldTicks(t, srv)
	srv.SetTickFrozen(true)
	simple := func(id string) string {
		return `place feature {type:"minecraft:simple_block",to_place:{id:"` + id + `"}} `
	}
	run := func(line string) {
		t.Helper()
		srv.RunLine(line)
	}
	step := func(n int) {
		for range n {
			run("tick step 1")
			servertest.RunTicks(t, srv, 1)
		}
	}
	run("fill 0 -50 0 20 -40 20 minecraft:air")
	run("setblock 1 -50 0 minecraft:oak_fence")
	run("setblock 3 -50 0 minecraft:stone")
	run("setblock 3 -49 0 minecraft:torch")
	run("setblock 5 -50 0 minecraft:stone")
	run("fill 8 -50 8 12 -46 12 minecraft:stone")
	run("setblock 10 -49 10 minecraft:air")
	run(simple("minecraft:oak_fence") + "0 -50 0")
	run(simple("minecraft:air") + "3 -50 0")
	run(simple("minecraft:sand") + "6 -45 0")
	run(`place feature {type:"minecraft:spring_feature",state:{id:"minecraft:water",properties:{falling:"true"}},valid_blocks:["minecraft:stone"],requires_block_below:false,rock_count:4,hole_count:1} 10 -48 10`)
	wantBlock(t, srv, 0, -50, 0, "minecraft:oak_fence", map[string]string{"east": "true"})
	wantBlock(t, srv, 1, -50, 0, "minecraft:oak_fence", map[string]string{"west": "true"})
	step(2)
	if _, ok := srv.FallingBlockVelocityY(); !ok {
		t.Error("no falling_block after 2 ticks")
	}
	wantBlock(t, srv, 3, -49, 0, "minecraft:air", nil)
	step(2)
	wantBlock(t, srv, 10, -49, 10, "minecraft:air", nil)
	step(1)
	wantBlock(t, srv, 10, -49, 10, "minecraft:water", map[string]string{"level": "8"})
}
