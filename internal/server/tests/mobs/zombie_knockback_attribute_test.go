package mobs

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestAZombieHonoursItsSavedKnockbackResistanceBaseAndModifiers(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Watcher")
	servertest.HoldTicks(t, srv)
	for _, line := range []string{
		"forceload add 20 20",
		`summon zombie 17.5 100 17.5 {NoAI:1b,Tags:["base"],attributes:[{id:"minecraft:knockback_resistance",base:0.5d}]}`,
		`summon zombie 25.5 100 25.5 {NoAI:1b,Tags:["mod"],attributes:[{id:"minecraft:knockback_resistance",base:0d,modifiers:[{id:"minecraft:test",amount:0.5d,operation:"add_value"}]}]}`,
		`summon husk 19.5 100 19.5 {NoAI:1b,Tags:["atkbase"]}`,
		`summon husk 27.5 100 27.5 {NoAI:1b,Tags:["atkmod"]}`,
	} {
		if out := srv.RunRconLine(line); len(out) != 1 {
			t.Fatalf("%s: %v", line, out)
		}
	}
	servertest.RunTicks(t, srv, 2)
	for _, tag := range []string{"base", "mod"} {
		srv.RunRconLine("damage @e[tag=" + tag + ",limit=1] 1 minecraft:mob_attack by @e[tag=atk" + tag + ",limit=1]")
		servertest.RunTicks(t, srv, 1)
		var id int32
		for _, m := range srv.Mobs() {
			if m.Kind == "minecraft:zombie" && (tag == "base") == (m.X < 21) {
				id = m.ID
			}
		}
		vx, _, vz, ok := srv.MobVelocity(id)
		if !ok {
			t.Fatalf("%s: zombie missing", tag)
		}
		if math.Abs(vx+0.1414) > 1e-3 || math.Abs(vz+0.1414) > 1e-3 {
			t.Errorf("%s: motion x/z = %.4f/%.4f, want -0.1414", tag, vx, vz)
		}
	}
}
