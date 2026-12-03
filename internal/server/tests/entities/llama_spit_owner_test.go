package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: LlamaSpit.onHitEntity hurts only for a LivingEntity owner.
func TestLlamaSpitWithoutLivingOwnerHurtsNothing(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Tester", servertest.OpsListing(t, "Tester"))
	const spit = `summon minecraft:llama_spit ~ ~2 ~ {Motion:[0.0,-0.5,0.0]`
	c.ChatCommand("summon minecraft:zombie ~3 ~ ~ {NoAI:1b,Health:20f,Tags:[\"z\"]}")
	servertest.AwaitSystemChatSaying(t, c, "commands.summon.success")
	c.ChatCommand("execute at @e[tag=z] run " + spit + "}")
	servertest.AwaitSystemChatSaying(t, c, "commands.summon.success")
	c.ChatCommand(spit + "}")
	servertest.AwaitSystemChatSaying(t, c, "commands.summon.success")
	servertest.ExpectNoHealth(t, srv, c, 20)
	c.ChatCommand("execute if entity @e[tag=z,nbt={Health:20f}]")
	servertest.AwaitSystemChatSaying(t, c, "commands.execute.conditional.pass")
}

// vanilla: LlamaSpit.onHitEntity
func TestLlamaSpitWithLlamaOwnerHurtsPlayer(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Tester", servertest.OpsListing(t, "Tester"))
	c.ChatCommand("summon minecraft:llama ~ ~5 ~ {NoAI:1b,UUID:[I;0,0,0,7]}")
	servertest.AwaitSystemChatSaying(t, c, "commands.summon.success")
	c.ChatCommand("summon minecraft:llama_spit ~ ~2 ~ {Owner:[I;0,0,0,7],Motion:[0.0,-0.5,0.0]}")
	servertest.AwaitSystemChatSaying(t, c, "commands.summon.success")
	servertest.RunTicks(t, srv, 1)
	if h := c.HealthReports(); len(h) == 0 {
		t.Fatal("a spit from a living llama did not hurt the player")
	}
}
