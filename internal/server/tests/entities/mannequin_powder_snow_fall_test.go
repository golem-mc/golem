package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestMannequinLandsOnFallingPowderSnow(t *testing.T) {
	t.Parallel()
	srv, c := joinMannequinOp(t, "SnowFall")
	c.ChatCommand("setblock 3 64 3 powder_snow")
	c.ChatCommand("summon mannequin 3.5 69 3.5")
	awaitMannequin(t, c, srv)
	c.Settle()
	servertest.RunTicks(t, srv, 12)
	if got := dataOfMannequin(t, c, srv, "Pos"); got != "[3.5d, 64.89999997615814d, 3.5d]" {
		t.Errorf("Pos after the drop = %s, want the 0.9 falling shape's top", got)
	}
	if got := dataOfMannequin(t, c, srv, "Health"); got != "19.0f" {
		t.Errorf("Health after the drop = %s, want 19.0f", got)
	}
}
