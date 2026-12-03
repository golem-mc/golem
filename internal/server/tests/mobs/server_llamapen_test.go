package mobs

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// TestSummoningAThousandLlamasIntoAPenKeepsTheClientConnected checks that the
// client can still exchange packets after a command doubles the herd.
// vanilla: LlamaFollowCaravanGoal.canUse
func TestSummoningAThousandLlamasIntoAPenKeepsTheClientConnected(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)
	for i := range 1024 {
		srv.RunRconLine(fmt.Sprintf("summon llama %d 64 %d {PersistenceRequired:1b}", i%32-16, i/32-16))
	}
	if got := len(srv.RunRconLine("execute as @e[type=llama] at @s run summon llama ~ ~ ~32 {PersistenceRequired:1b}")); got != 1024 {
		t.Fatalf("the command answered %d summons, want 1024", got)
	}
	servertest.RunTicks(t, srv, 5)
	c.Settle()
}
