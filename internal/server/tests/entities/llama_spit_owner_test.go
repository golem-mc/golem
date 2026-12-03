package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

const summonFallingSpit = `summon minecraft:llama_spit ~ ~2 ~ {Motion:[0.0,-0.5,0.0]`

// vanilla: LlamaSpit.onHitEntity hurts only for a LivingEntity owner.
func TestLlamaSpitWithoutLivingOwnerHurtsNothing(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalTestConfig()
	cfg.Difficulty = "normal"
	srv, c := servertest.Join(t, cfg, "Tester", servertest.OpsListing(t, "Tester"))
	servertest.HoldTicks(t, srv)
	for _, cmd := range []string{
		`summon minecraft:zombie ~3 ~ ~ {NoAI:1b,Health:20f,Tags:["zombie_target"]}`,
		`summon minecraft:mannequin ~-3 ~ ~ {immovable:1b,Health:20f,Tags:["mannequin_target"]}`,
		"execute at @e[tag=zombie_target] run " + summonFallingSpit + "}",
		"execute at @e[tag=mannequin_target] run " + summonFallingSpit + "}",
		summonFallingSpit + "}",
	} {
		c.ChatCommand(cmd)
		servertest.AwaitSystemChatSaying(t, c, "commands.summon.success")
	}
	servertest.ExpectNoHealth(t, srv, c, 20)
	for _, tag := range []string{"zombie_target", "mannequin_target"} {
		c.ChatCommand("execute if entity @e[tag=" + tag + ",nbt={Health:20f}]")
		servertest.AwaitSystemChatSaying(t, c, "commands.execute.conditional.pass")
	}
}

// vanilla: LlamaSpit.onHitEntity, EntityReference.getEntity
func TestLlamaSpitWithLivingOwnerHurtsPlayer(t *testing.T) {
	for _, tc := range []struct {
		name, summon  string
		nether, dying bool
	}{
		{name: "llama", summon: `summon minecraft:llama ~ ~5 ~ {NoAI:1b,UUID:[I;0,0,0,8]}`},
		{name: "distant mannequin", summon: `summon minecraft:mannequin ~22 ~ ~ {immovable:1b,UUID:[I;0,0,0,8]}`},
		{name: "armor stand", summon: `summon minecraft:armor_stand ~22 ~ ~ {NoGravity:1b,UUID:[I;0,0,0,8]}`},
		{name: "llama in another dimension", nether: true, summon: `execute in minecraft:the_nether run summon minecraft:llama 4.5 100 4.5 {NoAI:1b,UUID:[I;0,0,0,8]}`},
		{name: "dying llama", dying: true, summon: `summon minecraft:llama ~ ~5 ~ {NoAI:1b,UUID:[I;0,0,0,8]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := servertest.SurvivalTestConfig()
			cfg.Difficulty = "normal"
			srv, c := servertest.Join(t, cfg, "Tester", servertest.OpsListing(t, "Tester"))
			servertest.HoldTicks(t, srv)
			if tc.nether {
				c.ChatCommand("execute in minecraft:the_nether run forceload add 4 4")
				servertest.AwaitSystemChatSaying(t, c, "commands.forceload.added")
			}
			c.ChatCommand(tc.summon)
			servertest.AwaitSystemChatSaying(t, c, "commands.summon.success")
			if tc.dying {
				c.ChatCommand("kill @e[type=minecraft:llama,limit=1]")
				servertest.AwaitSystemChatSaying(t, c, "commands.kill.success.single")
			}
			c.ChatCommand(summonFallingSpit + ",Owner:[I;0,0,0,8]}")
			servertest.AwaitSystemChatSaying(t, c, "commands.summon.success")
			r := protocol.NewReader(c.ExpectWithinTicks(srv, 5, protocol.IDPlaySetHealth))
			if health := r.ReadF32(); r.Err() != nil || health != 19 {
				t.Fatalf("health after spit hit = %v, want 19 (read error %v)", health, r.Err())
			}
		})
	}
}
