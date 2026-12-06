package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func mobsOfKind(srv *server.Server, kind string) (n int) {
	for _, m := range srv.Mobs() {
		if m.Kind == kind {
			n++
		}
	}
	return n
}

func TestMannequinMobEffects(t *testing.T) {
	for _, tc := range []struct {
		name, effect string
		setup        []string
		observe      func(*server.Server) bool
	}{
		{"oozing", "oozing", nil, func(srv *server.Server) bool { return mobsOfKind(srv, "minecraft:slime") > 0 }},
		{"weaving", "weaving", nil, func(srv *server.Server) bool {
			cobweb := servertest.BlockState(t, "minecraft:cobweb")
			for x := int32(4); x <= 9; x++ {
				for y := int32(63); y <= 66; y++ {
					for z := int32(4); z <= 9; z++ {
						if srv.BlockAt(x, y, z) == cobweb {
							return true
						}
					}
				}
			}
			return false
		}},
		{"wind charged", "wind_charged", []string{"summon pig 8.5 64 6.5"}, func(srv *server.Server) bool {
			for _, m := range srv.Mobs() {
				if m.Kind == "minecraft:pig" && m.X > 9.5 {
					return true
				}
			}
			return false
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := joinMannequinOp(t, "Caster")
			for _, line := range tc.setup {
				c.ChatCommand(line)
			}
			c.ChatCommand(`summon mannequin 6.5 64 6.5 {active_effects:[{id:"` + tc.effect + `",duration:1000}]}`)
			awaitMannequin(t, c, srv)
			c.ChatCommand("kill @e[type=mannequin]")
			c.Settle()
			servertest.RunTicks(t, srv, 40)
			if !tc.observe(srv) {
				t.Errorf("a mannequin carrying %s left nothing behind when it died", tc.effect)
			}
		})
	}
}

func TestMannequinInfestedHurt(t *testing.T) {
	srv, c := joinMannequinOp(t, "Caster")
	c.ChatCommand(`summon mannequin 6.5 64 6.5 {active_effects:[{id:"infested",duration:100000}]}`)
	awaitMannequin(t, c, srv)
	for range 140 {
		c.ChatCommand("damage @e[type=mannequin,limit=1] 0.01")
		c.Settle()
		servertest.RunTicks(t, srv, 11)
		if mobsOfKind(srv, "minecraft:silverfish") > 0 {
			return
		}
	}
	t.Error("140 hurts of an infested mannequin spawned no silverfish")
}

func TestMannequinWindBurstPushesStand(t *testing.T) {
	for _, tc := range []struct {
		name, rule string
		pushed     bool
	}{
		{"griefing", "true", true},
		{"no griefing", "false", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := joinMannequinOp(t, "Caster")
			c.ChatCommand("gamerule mob_griefing " + tc.rule)
			c.ChatCommand("summon armor_stand 8.5 64 6.5")
			c.ChatCommand(`summon painting 8 66 4 {variant:"minecraft:kebab",facing:0b}`)
			c.ChatCommand(`summon mannequin 6.5 64 6.5 {active_effects:[{id:"wind_charged",duration:1000}]}`)
			awaitMannequin(t, c, srv)
			c.ChatCommand("kill @e[type=mannequin]")
			c.Settle()
			servertest.RunTicks(t, srv, 40)
			stands := srv.ArmorStandsInDimension("minecraft:overworld")
			if len(stands) != 1 {
				t.Fatalf("%d armor stands after the burst, want 1", len(stands))
			}
			if srv.PaintingCount() != 1 {
				t.Errorf("%d paintings after the burst with mob_griefing %s, want 1", srv.PaintingCount(), tc.rule)
			}
			if moved := stands[0].X > 9; moved != tc.pushed {
				t.Errorf("armor stand at x = %.2f with mob_griefing %s, pushed = %v want %v", stands[0].X, tc.rule, moved, tc.pushed)
			}
		})
	}
}
