package entities

import (
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// rconPosY reads the first matching entity's y through /data get.
func rconPosY(t *testing.T, srv *server.Server, selector string) float64 {
	t.Helper()
	out := srv.RunRconLine("data get entity " + selector + " Pos[1]")
	if len(out) != 1 || len(out[0].With) != 2 {
		t.Fatalf("no Pos[1] for %s: %v", selector, out)
	}
	y, err := strconv.ParseFloat(strings.TrimSuffix(out[0].With[1].Plain(), "d"), 64)
	if err != nil {
		t.Fatal(err)
	}
	return y
}

// vanilla: BigDripleafBlock.entityInside, canEntityTilt
func TestMannequinTiltsBigDripleaf(t *testing.T) {
	t.Parallel()
	srv, _ := joinMannequinOp(t, "Tilter")
	untilted := servertest.MustState(t, "minecraft:big_dripleaf", map[string]string{"facing": "north", "tilt": "none", "waterlogged": "false"})
	srv.RunRconLine("fill 0 -61 3 6 -50 8 air")
	srv.RunRconLine("setblock 2 -61 5 clay")
	srv.RunRconLine("setblock 2 -60 5 big_dripleaf[facing=north]")
	srv.RunRconLine("summon mannequin 2.5 -58.8 5.5")
	servertest.RunTicks(t, srv, 5)
	if srv.BlockAt(2, -60, 5) == untilted {
		t.Error("the leaf under the mannequin is still tilt=none after 5 ticks")
	}
	servertest.RunTicks(t, srv, 35)
	if y := rconPosY(t, srv, "@e[type=mannequin,limit=1]"); y >= -59.5 {
		t.Errorf("mannequin y = %v after 40 ticks, want it dropped through below -59.5", y)
	}
}

// vanilla: HoneyBlock.entityInside, isSlidingDown, doSlideMovement
func TestBodiesSlideDownHoneyWall(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		kind, extra string
		want        float64
	}{
		{"experience_orb", "", -57.283},
		{"falling_block", `,BlockState:{Name:"minecraft:white_concrete_powder"},Time:1`, -57.408},
		{"mannequin", "", -57.125},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			srv, _ := joinMannequinOp(t, "Slider")
			srv.RunRconLine("fill 0 -61 3 6 -50 8 air")
			srv.RunRconLine("fill 3 -60 5 3 -55 5 honey_block")
			srv.RunRconLine("summon " + tc.kind + " 2.5 -56.0 5.5 {Motion:[0.2d,0.0d,0.0d]" + tc.extra + "}")
			servertest.RunTicks(t, srv, 10)
			y := rconPosY(t, srv, "@e[type="+tc.kind+",limit=1]")
			if d := y - tc.want; d > 0.05 || d < -0.05 {
				t.Errorf("y after 10 ticks = %v, want %v", y, tc.want)
			}
		})
	}
}
