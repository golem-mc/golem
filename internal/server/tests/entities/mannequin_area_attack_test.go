package entities

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestAreaAttacksHurtMannequin(t *testing.T) {
	for _, tc := range []struct {
		name, command string
		setup         []string
		health        float64
	}{
		{"firework burst", `summon firework_rocket 5.5 65.5 2 {LifeTime:0,FireworksItem:{id:"minecraft:firework_rocket",count:1,components:{"minecraft:fireworks":{explosions:[{shape:"small_ball"},{shape:"star"}]}}}}`, nil, 13.667},
		{"evoker fangs", `summon evoker_fangs 5.5 64 0.5 {Warmup:0}`, nil, 14},
		{"evoker fangs of an ally", `summon evoker_fangs 5.5 64 0.5 {Warmup:0,Owner:[I;1,2,3,4]}`, []string{
			"team add allies", "summon evoker 20.5 64 0.5 {NoAI:1b,UUID:[I;1,2,3,4]}",
			"team join allies @e[type=evoker]", "team join allies @e[type=mannequin]",
		}, 20},
		{"falling anvil", `summon falling_block 5.5 69 0.5 {BlockState:{Name:"minecraft:anvil"},Time:1,HurtEntities:1b,FallHurtAmount:2f,FallHurtMax:40}`, nil, 12},
		{"falling dripstone", `summon falling_block 5.5 69 0.5 {BlockState:{Name:"minecraft:pointed_dripstone"},Time:1,HurtEntities:1b,FallHurtAmount:2f,FallHurtMax:40}`, nil, 12},
		{"dragon fireball cloud", `summon dragon_fireball 9.4 67 0.5 {Motion:[0.0,-0.5,0.0],acceleration_power:0.0d}`, nil, 14},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := joinMannequinOp(t, "Caster")
			c.ChatCommand("summon mannequin 5.5 64 0.5")
			awaitMannequin(t, c, srv)
			servertest.RunTicks(t, srv, 5)
			for _, line := range tc.setup {
				c.ChatCommand(line)
			}
			servertest.RunTicks(t, srv, 5)
			c.ChatCommand(tc.command)
			c.Settle()
			servertest.RunTicks(t, srv, 30)
			health, alive := mannequinData(t, c, srv, "Health")
			if !alive || math.Abs(health-tc.health) > 0.01 {
				t.Errorf("mannequin health = %v (present %t), want %v", health, alive, tc.health)
			}
		})
	}
}
