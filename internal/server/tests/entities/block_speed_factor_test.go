package entities

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// vanilla: Entity.move (getBlockSpeedFactor), SlimeBlock.stepOn
func TestBodiesSlowOnSoulSandAndSlime(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, "Pusher", servertest.OpsListing(t, "Pusher"))
	servertest.HoldTicks(t, srv)
	// A player within eight blocks draws an orb to them.
	srv.RunLine("tp Pusher 1.5 100 20")
	floors := []struct {
		block registry.Block
		x     float64
	}{{registry.BlockSoulSand, 1.5}, {registry.BlockSlimeBlock, 21.5}}
	for _, f := range floors {
		for x := int32(f.x) - 1; x <= int32(f.x)+2*5; x++ {
			for z := int32(-1); z <= 11; z++ {
				srv.SetBlock(x, 99, z, f.block.DefaultState())
			}
		}
	}
	bodies := []struct {
		kind string
		nbt  string
		want [2]float64 // soul sand, slime block
	}{
		{"experience_orb", "", [2]float64{0.196, math.NaN()}},
		{"oak_boat", "", [2]float64{0.18, 0.064}},
		{"minecart", "", [2]float64{0.152, 0.064}},
		{"tnt", "fuse:400s,", [2]float64{math.NaN(), 0.1372}},
		{"armor_stand", "", [2]float64{math.NaN(), math.NaN()}},
	}
	for _, f := range floors {
		for i, b := range bodies {
			// Apart, so the bodies do not push each other.
			c.ChatCommand(fmt.Sprintf("summon %s %v 100 1 {%sMotion:[0d,0d,0.5d]}", b.kind, f.x+float64(2*i), b.nbt))
		}
	}
	pathOrbs := []struct {
		name        string
		x, z, speed float64
		axis        int
	}{
		{"along the path", 13.5, 1.5, 0.125, 2},
		{"off the edge", 15.5, 1.75, 0.5, 2},
		{"along X", 18.25, 1.5, 0.5, 0},
	}
	for _, orb := range pathOrbs {
		srv.SetBlock(int32(orb.x), 98, 1, registry.BlockSoulSand.DefaultState())
		srv.SetBlock(int32(orb.x), 99, 1, registry.BlockDirtPath.DefaultState())
		motion := [3]float64{}
		motion[orb.axis] = orb.speed
		c.ChatCommand(fmt.Sprintf("summon experience_orb %v 99.9375 %v {Motion:[%vd,0d,%vd]}", orb.x, orb.z, motion[0], motion[2]))
	}
	srv.SetBlock(11, 99, 1, registry.BlockStone.DefaultState())
	c.ChatCommand("summon experience_orb 11.25 100 1.5 {Motion:[0.5d,0d,0d]}")
	c.Settle()
	servertest.RunTicks(t, srv, 1)
	if got, want := motionAxis(srv, "experience_orb", 11.25, 0), 0.2940000295639038; got != want {
		t.Errorf("experience orb on stone: Motion[0] = %v, want %v", got, want)
	}
	for _, orb := range pathOrbs {
		drag := float32(0.98)
		drag *= 0.6
		want := orb.speed * float64(float32(0.4)) * float64(drag)
		if got := motionAxis(srv, "experience_orb", orb.x, orb.axis); math.IsNaN(got) || math.Abs(got-want) > 1e-8 {
			t.Errorf("experience_orb sliding %s: Motion[%d] = %v, want %v", orb.name, orb.axis, got, want)
		}
	}
	for fi, f := range floors {
		for i, b := range bodies {
			if want := b.want[fi]; !math.IsNaN(want) {
				if got := motionZ(srv, b.kind, f.x+float64(2*i)); math.Abs(got-want) > 1e-4 {
					t.Errorf("%s on %v: Motion[2] = %v, want %v", b.kind, f.block, got, want)
				}
			}
		}
	}
	// An armor stand's first tick only settles its velocity.
	servertest.RunTicks(t, srv, 1)
	if got := motionZ(srv, "armor_stand", floors[1].x+8); math.Abs(got-0.172) > 1e-3 {
		t.Errorf("armor_stand on slime_block at tick 2: Motion[2] = %v, want 0.172", got)
	}
}

func TestAnOrbStopsOnADirtPathOverSoulSand(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, "Watcher", servertest.OpsListing(t, "Watcher"))
	servertest.HoldTicks(t, srv)
	srv.RunLine("tp Watcher 94.5 104 114.5")
	t.Cleanup(srv.HoldChunk(103, 114))
	for x := int32(103); x <= 105; x++ {
		srv.SetBlock(x, 98, 114, registry.BlockSoulSand.DefaultState())
		srv.SetBlock(x, 99, 114, registry.BlockDirtPath.DefaultState())
	}
	srv.RunLine("summon experience_orb 103.85 99.9375 114.5 {Motion:[0.5d,0d,0d]}")
	c.Settle()
	servertest.RunTicks(t, srv, 20)
	pos := livingData(t, c, "@e[type=experience_orb,limit=1]", "Pos[0]")
	x, err := strconv.ParseFloat(strings.TrimSuffix(pos, "d"), 64)
	const want = 104.5036550394
	if err != nil || math.IsNaN(x) || math.Abs(x-want) > 1e-7 {
		t.Errorf("orb X after 20 ticks = %s, want %.10f within 1e-7 blocks", pos, want)
	}
}

func motionZ(srv *server.Server, kind string, x float64) float64 {
	return motionAxis(srv, kind, x, 2)
}

func motionAxis(srv *server.Server, kind string, x float64, axis int) float64 {
	sel := fmt.Sprintf("@e[type=minecraft:%s,x=%v,y=100,z=1,distance=..2,limit=1]", kind, x)
	for _, text := range srv.RunLine("data get entity " + sel + fmt.Sprintf(" Motion[%d]", axis)) {
		if text.Translate == "commands.data.entity.query" && len(text.With) == 2 {
			z, _ := strconv.ParseFloat(strings.TrimSuffix(text.With[1].Plain(), "d"), 64)
			return z
		}
	}
	return math.NaN()
}
