package commands

import (
	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestExecuteStopsAtTheForkLimit(t *testing.T) {
	t.Parallel()
	srv, c := servertest.StartExecuteWorld(t, "Testificate")
	for i := range 3 {
		srv.SetMobNoAI(srv.SpawnMob("minecraft:cow", 4.5+2*float64(i), 64, 4.5))
	}
	c.Settle()
	const chain = "execute as @e[type=minecraft:cow] as @e[type=minecraft:cow] run say hi"

	srv.SetGameRuleValue("max_command_forks", 10)
	c.ChatCommand(chain)
	for range 9 {
		c.ExpectPlay(protocol.IDPlayDisguisedChat)
	}
	expectNoChat(t, c)

	srv.SetGameRuleValue("max_command_forks", 9)
	c.ChatCommand(chain)
	expectNoChat(t, c)
	srv.SetGameRuleValue("max_command_forks", 3)
	c.ChatCommand("execute as @e[type=minecraft:cow] run say hi")
	expectNoChat(t, c)

	srv.SetGameRuleValue("max_command_forks", 1)
	c.ChatCommand("execute positioned ~ ~ ~ run say hi")
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, commandErrorNumbersForTest("command.forkLimit", 1)) {
		t.Errorf("positioned at the limit answered % X, want the fork limit's refusal", got)
	}
	expectNoChat(t, c)
	c.ChatCommand("execute as @s run say hi")
	expectNoChat(t, c)
	c.ChatCommand("execute if entity @s")
	if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, conditionalPassCountForTest(1)) {
		t.Errorf("a chain ending on its conditional answered % X, want the pass", got)
	}
	c.Disconnect()
}
