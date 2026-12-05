package survival

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

func TestOrbsFlyingIntoPowderSnowAreHeldAndKickUpSnowflakes(t *testing.T) {
	t.Parallel()
	srv, c := inPowderSnowPit(t)
	c.ChatCommand("gamemode spectator")
	ids := make([]int32, 10)
	for i := range ids {
		c.ChatCommand(fmt.Sprintf("summon minecraft:experience_orb 3.6 64.9 %.2f {Value:%d,Motion:[0.6d,0.0d,0.0d]}",
			4.3+0.25*float64(i), i+1))
		ids[i] = c.AwaitSpawn(protocol.EntityTypeExperienceOrb).EntityID
	}
	c.Settle()

	srv.TickEntities(1)
	flakes := collectSnowflakes(c)
	if len(flakes) == 0 || len(flakes) == 20 {
		t.Fatalf("ten orbs flying into the snow kicked up %d snowflakes, want about half of 20", len(flakes))
	}
	for _, p := range flakes {
		if !isSnowflakeAbove(p, 65, 66) || p.X < 4 || p.X > 4.5 {
			t.Errorf("snowflake = %+v, want one at the orb's x past 4 and y 65 or 66 rising 0.05, sideways under 1/12, ALTERNATIVE", p)
		}
	}

	srv.TickEntities(2)
	held := make([]float64, len(ids))
	for i, id := range ids {
		held[i], _, _, _ = srv.OrbPos(id)
	}
	srv.TickEntities(4)
	if flakes := collectSnowflakes(c); len(flakes) != 0 {
		t.Errorf("orbs held in the snow kicked up %d snowflakes, want none", len(flakes))
	}
	for i, id := range ids {
		x, _, _, ok := srv.OrbPos(id)
		if !ok {
			t.Fatalf("orb %d is gone", id)
		}
		if x != held[i] || x > 5 {
			t.Errorf("orb %d at x %v after %v, want it held still short of x 5", id, x, held[i])
		}
	}
}
