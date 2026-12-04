package mobs

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// TestAMobCollidingOnEnteringALadderCellIsLifted checks the climb lift reads
// the cell the move ended in: a chicken pushed into a ladder cell against a
// wall rises, one whose ladder is elsewhere stays on the floor.
// vanilla: LivingEntity.handleRelativeFrictionAndCalculateMovement
func TestAMobCollidingOnEnteringALadderCellIsLifted(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Watcher")
	servertest.HoldTicks(t, srv)

	for _, line := range []string{
		"forceload add 8 8",
		"fill 6 -61 6 12 -61 12 minecraft:stone",
		"fill 6 -60 6 12 -55 12 minecraft:air",
		"fill 10 -60 8 10 -59 8 minecraft:stone",
		"setblock 9 -60 8 minecraft:ladder[facing=west]",
		"fill 10 -60 10 10 -59 10 minecraft:stone",
	} {
		if out := srv.RunRconLine(line); len(out) != 1 {
			t.Fatalf("%s: %v", line, out)
		}
	}
	for _, z := range []float64{8.5, 10.5} {
		cmd := fmt.Sprintf(`summon minecraft:chicken 8.95 -60 %.1f {PersistenceRequired:1b,Motion:[1.0d,0d,0d]}`, z)
		if out := srv.RunRconLine(cmd); len(out) != 1 || out[0].Translate != "commands.summon.success" {
			t.Fatalf("%s: %v", cmd, out)
		}
	}
	servertest.RunTicks(t, srv, 3)

	var enter, other float64
	for _, m := range srv.Mobs() {
		if m.Kind != "minecraft:chicken" {
			continue
		}
		if m.Z < 9.5 {
			enter = m.Y
		} else {
			other = m.Y
		}
	}
	if enter < -59.9 {
		t.Errorf("the chicken entering the ladder is at Y %.3f, want lifted above -60", enter)
	}
	if other > -59.99 {
		t.Errorf("the chicken beside no ladder is at Y %.3f, want on the floor", other)
	}
}
