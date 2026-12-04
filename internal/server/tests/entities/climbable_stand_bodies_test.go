package entities

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestStandBodiesSlideDownLadders(t *testing.T) {
	t.Parallel()
	srv, _ := joinMannequinOp(t, "Climber")
	srv.RunLine("forceload add 0 -1 0 0")
	srv.RunLine("fill 0 99 0 15 120 9 air")
	srv.RunLine("fill 0 99 0 15 99 6 stone")
	for _, x := range []int{1, 4, 7} {
		srv.RunLine("fill " + strconv.Itoa(x) + " 100 3 " + strconv.Itoa(x) + " 110 3 stone")
		srv.RunLine("fill " + strconv.Itoa(x) + " 100 2 " + strconv.Itoa(x) + " 110 2 ladder[facing=north]")
	}
	srv.RunLine("fill 13 100 3 13 112 3 stone")
	srv.RunLine("setblock 13 110 2 ladder[facing=north]")
	srv.RunLine("fill 12 100 3 12 112 3 stone")
	srv.RunLine("setblock 12 110 2 ladder[facing=north]")
	srv.RunLine("fill 10 100 3 10 112 3 stone")
	srv.RunLine("setblock 10 110 2 ladder[facing=north]")
	srv.RunLine("fill 15 100 3 15 112 3 stone")
	srv.RunLine("setblock 15 110 2 ladder[facing=north]")
	srv.RunLine("setblock 14 110 0 stone")
	srv.RunLine("setblock 14 110 -1 ladder[facing=north]")
	srv.RunLine("setblock 8 110 7 stone")
	srv.RunLine("setblock 8 110 6 ladder[facing=north]")
	srv.RunLine("setblock 5 110 7 stone")
	srv.RunLine("setblock 5 110 8 vine[north=true]")
	srv.RunLine("fill 6 110 9 6 111 9 stone")
	srv.RunLine("fill 10 110 12 11 112 13 air")
	srv.RunLine("fill 10 110 13 11 112 13 stone")
	srv.RunLine("setblock 11 110 12 ladder[facing=north]")
	srv.RunLine("setblock 11 111 12 skeleton_skull")
	srv.RunLine("setblock 3 114 -2 slime_block")
	srv.RunLine("fill 1 110 10 3 112 12 air")
	srv.RunLine("fill 1 109 10 3 109 12 stone")

	read := func(target, path string) float64 {
		t.Helper()
		fb := srv.RunLine("data get entity " + target + " " + path)
		if len(fb) != 1 || fb[0].Translate != "commands.data.entity.query" || len(fb[0].With) != 2 {
			t.Fatalf("querying %s on %s returned %v", path, target, fb)
		}
		v, err := strconv.ParseFloat(strings.TrimRight(fb[0].With[1].Plain(), "dfbs"), 64)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	srv.RunLine("summon mannequin 1.5 110 2.5 {Tags:[mannequin_top]}")
	srv.RunLine("summon armor_stand 4.5 110 2.5 {Tags:[stand_top]}")
	srv.RunLine("summon mannequin 7.5 105 2.5 {Tags:[mannequin_low]}")
	srv.RunLine("summon mannequin 13.5 110.05 2.5 {Tags:[mannequin_edge],Motion:[0.0d,-0.3d,0.1d]}")
	srv.RunLine("summon mannequin 12.5 110.15 2.5 {Tags:[mannequin_boundary],Motion:[0.0d,-0.3d,0.1d]}")
	srv.RunLine("summon mannequin 10.5 111.05 2.5 {Tags:[mannequin_entry],Motion:[0.0d,-0.3d,0.1d]}")
	srv.RunLine("summon mannequin 15.5 110.5 2.5 {Tags:[mannequin_graze],Motion:[0.0d,-0.1d,0.012505d]}")
	srv.RunLine("summon mannequin 14.5 110.5 -0.49999999999999994 {Tags:[mannequin_tolerance],Motion:[0.0d,-0.1d,0.012509988078818368d]}")
	srv.RunLine("summon mannequin 7.999999999999999 110.5 6.5 {Tags:[mannequin_edge_x],Motion:[0.0d,-0.1d,0.1d]}")
	srv.RunLine("summon mannequin 5.6 110.5 8.75 {Tags:[mannequin_corner],Motion:[0.12d,-0.1d,-0.15d]}")
	srv.RunLine("summon mannequin 3.9 115.05 -1.5 {Tags:[mannequin_slime],Motion:[0.7d,-0.3d,0d]}")
	srv.RunLine("summon mannequin 2.5 110.0001 11.5 {Tags:[mannequin_short_fall],fall_distance:3.99995d,Motion:[0.0d,-0.6d,0.0d]}")
	srv.RunLine("summon armor_stand 10.9999 110.5 12.75 {Tags:[stand_short_step],Motion:[0.01d,0.0d,0.1d]}")
	servertest.RunTicks(t, srv, 2)
	for _, c := range []struct {
		tag  string
		want float64
	}{{"mannequin_graze", 110.250}, {"mannequin_tolerance", 110.518}, {"mannequin_corner", 110.250}, {"mannequin_edge_x", 110.224}, {"stand_short_step", 110.422}, {"mannequin_slime", 115.228}, {"mannequin_short_fall", 110.0001}} {
		if y := read("@e[tag="+c.tag+",limit=1]", "Pos[1]"); math.Abs(y-c.want) > 0.001 {
			t.Errorf("%s: Y after 2 ticks = %v, want %v", c.tag, y, c.want)
		}
	}
	if h := read("@e[tag=mannequin_short_fall,limit=1]", "Health"); h != 19 {
		t.Errorf("mannequin after a clipped short fall: health = %v, want 19", h)
	}
	servertest.RunTicks(t, srv, 4)
	if y := read("@e[tag=mannequin_entry,limit=1]", "Pos[1]"); math.Abs(y-110.592) > 0.001 {
		t.Errorf("mannequin entering the rung: Y after 6 ticks = %v, want 110.592", y)
	}
	if y := read("@e[tag=mannequin_edge,limit=1]", "Pos[1]"); math.Abs(y-108.049) > 0.001 {
		t.Errorf("mannequin leaving the rung: Y after 6 ticks = %v, want 108.049", y)
	}
	if y := read("@e[tag=mannequin_boundary,limit=1]", "Pos[1]"); math.Abs(y-108.149) > 0.001 {
		t.Errorf("mannequin at the rung boundary: Y after 6 ticks = %v, want 108.149", y)
	}
	servertest.RunTicks(t, srv, 14)
	for _, tag := range []string{"mannequin_top", "stand_top"} {
		if y := read("@e[tag="+tag+",limit=1]", "Pos[1]"); math.Abs(y-107.222) > 0.001 {
			t.Errorf("%s: Y after 20 ticks = %v, want 107.222", tag, y)
		}
	}
	servertest.RunTicks(t, srv, 15)
	low := "@e[tag=mannequin_low,limit=1]"
	if y := read(low, "Pos[1]"); math.Abs(y-100) > 0.001 {
		t.Errorf("mannequin did not reach the floor: Y = %v", y)
	}
	if h := read(low, "Health"); h != 20 {
		t.Errorf("mannequin health = %v, want 20", h)
	}
}

func TestStandBodiesLiftOnWaterloggedLadders(t *testing.T) {
	t.Parallel()
	srv, _ := joinMannequinOp(t, "WaterClimber")
	srv.RunLine("forceload add 0 0")
	srv.RunLine("fill 0 109 1 10 113 3 stone")
	srv.RunLine("fill 1 110 2 9 112 2 water")
	srv.RunLine("setblock 2 110 2 ladder[facing=north,waterlogged=true]")
	srv.RunLine("setblock 5 110 2 ladder[facing=north,waterlogged=true]")
	srv.RunLine("setblock 8 111 2 ladder[facing=north,waterlogged=true]")
	srv.RunLine("summon mannequin 2.5 111.05 2.5 {Tags:[mannequin_entry],Motion:[0.0d,-0.2d,0.1d]}")
	srv.RunLine("summon armor_stand 5.5 111.05 2.5 {Tags:[stand_entry],Motion:[0.0d,-0.2d,0.1d]}")
	srv.RunLine("summon mannequin 8.5 111.05 2.5 {Tags:[mannequin_exit],Motion:[0.0d,-0.2d,0.1d]}")
	servertest.RunTicks(t, srv, 1)
	for _, c := range []struct {
		tag string
		vy  float64
	}{{"mannequin_entry", 0.155}, {"stand_entry", 0.155}, {"mannequin_exit", -0.165}} {
		target := "@e[tag=" + c.tag + ",limit=1]"
		if y := rconData(t, srv, target, "Pos[1]"); math.Abs(y-110.85) > 0.001 {
			t.Errorf("%s: Y after 1 tick = %v, want 110.85", c.tag, y)
		}
		if vz := rconData(t, srv, target, "Motion[2]"); vz != 0 {
			t.Errorf("%s: Z velocity after collision = %v, want 0", c.tag, vz)
		}
		if vy := rconData(t, srv, target, "Motion[1]"); math.Abs(vy-c.vy) > 1e-6 {
			t.Errorf("%s: vertical velocity after 1 tick = %v, want %v", c.tag, vy, c.vy)
		}
	}
}
