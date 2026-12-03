package commands

import (
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: SummonCommand.createEntity loads the empty tag before finalizeSpawn.
func TestBareSummonLoadsMobDefaults(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelType = "minecraft:flat"
	srv, _ := servertest.Join(t, cfg, "Alice")
	servertest.HoldTicks(t, srv)

	cases := []struct{ kind, field, want string }{
		{"fox", "CanPickUpLoot", "0b"},
		{"panda", "CanPickUpLoot", "0b"},
		{"villager", "CanPickUpLoot", "0b"},
		{"dolphin", "CanPickUpLoot", "0b"},
		{"pillager", "CanPickUpLoot", "1b"},
		{"piglin", "CanPickUpLoot", "1b"},
		{"copper_golem", "PersistenceRequired", "0b"},
		{"elder_guardian", "PersistenceRequired", "0b"},
		{"polar_bear", "anger_end_time", "-1L"},
		{"iron_golem", "anger_end_time", "-1L"},
		{"bat", "BatFlags", "0b"},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			out := srv.RunRconLine("summon minecraft:" + tc.kind + " 4.5 -60 4.5")
			if len(out) != 1 || out[0].Translate != "commands.summon.success" {
				t.Fatalf("summon: %+v", out)
			}
			out = srv.RunRconLine("data get entity @e[type=minecraft:" + tc.kind + ",limit=1] " + tc.field)
			if len(out) != 1 || out[0].Translate != "commands.data.entity.query" || len(out[0].With) != 2 {
				t.Fatalf("query %s: %+v", tc.field, out)
			}
			if got := out[0].With[1].Plain(); got != tc.want {
				t.Errorf("%s = %s, want %s", tc.field, got, tc.want)
			}
		})
	}
	t.Run("finalization", func(t *testing.T) {
		// Pillager.finalizeSpawn equips a crossbow after the tag loads.
		out := srv.RunRconLine("data get entity @e[type=pillager,limit=1] equipment.mainhand.id")
		if len(out) != 1 || out[0].Translate != "commands.data.entity.query" || len(out[0].With) != 2 || out[0].With[1].Plain() != `"minecraft:crossbow"` {
			t.Fatalf("bare pillager's crossbow: %+v", out)
		}
		out = srv.RunRconLine("summon minecraft:pillager 6.5 -60 4.5 {}")
		if len(out) != 1 || out[0].Translate != "commands.summon.success" {
			t.Fatalf("summon with an explicit empty tag: %+v", out)
		}
		out = srv.RunRconLine("data get entity @e[type=pillager,x=6.5,y=-60,z=4.5,distance=..1,limit=1] equipment.mainhand.id")
		if len(out) != 1 || len(out[0].Extra) != 1 || out[0].Extra[0].Translate != "arguments.nbtpath.nothing_found" {
			t.Errorf("empty-tag pillager should have no crossbow: %+v", out)
		}
	})
}

// vanilla: Entity.saveWithoutId and each kind's addAdditionalSaveData.
func TestSummonedEntitySaveDefaults(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, "Alice", servertest.OpsListing(t, "Alice"))
	servertest.HoldTicks(t, srv)

	cases := []struct{ kind, want, absent string }{
		{"text_display", `{text:""}`, "NoAI"},
		{"block_display", `{}`, "NoAI"},
		{"item_display", `{}`, "NoAI"},
		{"interaction", `{}`, "NoAI"},
		{"marker", `{}`, "NoAI"},
		{"vex", `{NoGravity:1b,NoAI:1b}`, ""},
		{"camel", `{Tame:1b,NoAI:1b}`, ""},
		{"camel_husk", `{Tame:1b,NoAI:1b}`, ""},
		{"happy_ghast", `{still_timeout:0,NoAI:1b}`, ""},
		{"allay", `{listener:{event_delay:0,selector:{tick:-1L}},NoAI:1b}`, ""},
		{"pillager", `{Inventory:[],NoAI:1b}`, ""},
		{"wandering_trader", `{Inventory:[],NoAI:1b}`, ""},
		{"mannequin", `{HurtTime:0s,DeathTime:0s,FallFlying:0b,current_impulse_context_reset_grace_time:0}`, "TicksFrozen NoAI"},
	}
	for _, tc := range cases {
		tag := `{NoAI:1b}`
		if tc.absent == "NoAI" {
			tag = `{NoAI:1b,CanPickUpLoot:1b,PersistenceRequired:1b,LeftHanded:1b,drop_chances:{mainhand:1f},leash:{UUID:[I;1,2,3,4]},home_pos:[I;1,2,3],home_radius:4,DeathLootTable:"minecraft:empty",DeathLootTableSeed:1L}`
		}
		c.ChatCommand("summon " + tc.kind + " 4.5 70 4.5 " + tag)
		servertest.AwaitSystemChatSaying(t, c, "commands.summon.success")
	}
	// vanilla: Vex.tick sets NoGravity after its first superclass tick.
	servertest.RunTicks(t, srv, 1)
	check := func(t *testing.T, client *servertest.Client) {
		t.Helper()
		for _, tc := range cases {
			t.Run(tc.kind, func(t *testing.T) {
				client.ChatCommand("execute if entity @e[type=" + tc.kind + ",nbt=" + tc.want + "]")
				line := servertest.FeedbackComponent(t, client)
				if line.Translate != "commands.execute.conditional.pass_count" {
					t.Errorf("saved defaults %s: %s", tc.want, line.Plain())
				}
				absent := tc.absent
				if absent == "NoAI" {
					absent += " CanPickUpLoot PersistenceRequired LeftHanded drop_chances leash home_pos home_radius DeathLootTable DeathLootTableSeed"
				}
				for key := range strings.FieldsSeq(absent) {
					client.ChatCommand("data get entity @e[type=" + tc.kind + ",limit=1] " + key)
					line = servertest.FeedbackComponent(t, client)
					if len(line.Extra) == 1 {
						line = line.Extra[0]
					}
					if line.Translate != "arguments.nbtpath.nothing_found" {
						t.Errorf("%s should be absent: %s", key, line.Plain())
					}
					if key != "NoAI" && key != "TicksFrozen" {
						continue
					}
					value := "1b"
					if key == "TicksFrozen" {
						value = "0"
					}
					client.ChatCommand("execute unless entity @e[type=" + tc.kind + ",nbt={" + key + ":" + value + "}]")
					line = servertest.FeedbackComponent(t, client)
					if line.Translate != "commands.execute.conditional.pass" {
						t.Errorf("unexpected NBT selector match: %s", line.Plain())
					}
				}
			})
		}
	}
	t.Run("summoned", func(t *testing.T) { check(t, c) })
	srv.FlushMobs()
	c.Disconnect()
	srv.Shutdown()
	again, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Alice"))
	servertest.FreezeUntilHeld(t, again)
	client := connect().Join("Alice")
	servertest.HoldTicks(t, again)
	servertest.UntilTicks(t, again, 20, "saved entities wake", func() bool {
		for _, tc := range cases {
			if len(again.SelectedEntities("minecraft:"+tc.kind)) != 1 {
				return false
			}
		}
		return true
	})
	t.Run("reloaded", func(t *testing.T) { check(t, client) })
}
