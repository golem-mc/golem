package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestMannequinLandsOnFallingPowderSnow(t *testing.T) {
	t.Parallel()
	srv, c := joinMannequinOp(t, "SnowFall")
	srv.RunLine("setblock 3 64 3 powder_snow")
	srv.RunLine("summon mannequin 3.5 64.8 3.5 {fall_distance:3.0d,Motion:[0.0d,0.16d,0.0d]}")
	servertest.RunTicks(t, srv, 1)
	if got := dataOfMannequin(t, c, srv, "fall_distance"); got != "0.0d" {
		t.Errorf("rising mannequin's fall = %s, want 0: it started inside the falling shape", got)
	}
	srv.RunLine("kill @e[type=mannequin]")
	srv.RunLine("summon mannequin 3.5 69 3.5")
	servertest.RunTicks(t, srv, 12)
	if got := dataOfMannequin(t, c, srv, "Pos"); got != "[3.5d, 64.89999997615814d, 3.5d]" {
		t.Errorf("Pos after the drop = %s, want the 0.9 falling shape's top", got)
	}
}
