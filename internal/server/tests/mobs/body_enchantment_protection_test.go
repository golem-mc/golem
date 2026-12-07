package mobs_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestProtectionOnABodyItemReducesDamage(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Smith", servertest.OpsListing(t, "Smith"))
	c.Settle()
	srv.StopTick()
	c.Settle()

	for _, tc := range []struct {
		kind       string
		entityType int32
		armor      string
		damageType string
		want       float32
	}{
		{"minecraft:horse", protocol.EntityTypeHorse, "minecraft:netherite_horse_armor", "minecraft:generic", 5.88},
		{"minecraft:wolf", protocol.EntityTypeWolf, "minecraft:wolf_armor", "minecraft:magic", 5.88},
	} {
		c.ChatCommand(fmt.Sprintf(`summon %s 4.5 64 0.5 {NoAI:1b,Tame:1b,Health:100f,attributes:[{id:"minecraft:max_health",base:100}],Tags:["t"],equipment:{body:{id:"%s",count:1,components:{"minecraft:enchantments":{"minecraft:protection":4}}}}}`, tc.kind, tc.armor))
		mob := c.ExpectMobSpawn(tc.entityType)
		srv.TickMobs(1)
		c.Settle()
		c.ChatCommand("damage @e[tag=t,limit=1] 7 " + tc.damageType)
		srv.TickMobs(2)
		got := mob.Health
		c.SettleAndCollect(func(id int32, data []byte) {
			if id != protocol.IDPlayEntityMetadata {
				return
			}
			if m, mine := servertest.ReadBodyMetadata(c, data, map[int32]bool{mob.EntityID: true}); mine && m.HasHealth {
				got = m.Health
			}
		})
		if lost := mob.Health - got; math.Abs(float64(lost-tc.want)) > 0.001 {
			t.Errorf("%s with Protection IV on its body lost %v of 7 %s, want %v", tc.kind, lost, tc.damageType, tc.want)
		}
		c.ChatCommand("kill @e[tag=t]")
		c.Settle()
	}
}

const fastBody = `{"anvil_cost":1,"description":{"text":"Fast"},"max_level":1,"weight":1,
	"min_cost":{"base":1,"per_level_above_first":0},"max_cost":{"base":50,"per_level_above_first":0},
	"slots":["body"],"supported_items":"#minecraft:enchantable/equippable",
	"effects":{"minecraft:location_changed":[{"effect":{"type":"minecraft:attribute",
	"attribute":"minecraft:movement_speed","id":"pack:fast","amount":0.1,"operation":"add_value"}}]}}`

func TestLocationChangedOnABodyItemAppliesItsModifier(t *testing.T) {
	cfg := servertest.MobTestConfig()
	cfg.LevelName = servertest.PackEnchantments(t, map[string]string{"data/pk/enchantment/fast.json": fastBody})
	srv, c := servertest.Join(t, cfg, "Smith", servertest.OpsListing(t, "Smith"))
	servertest.HoldTicks(t, srv)
	c.ChatCommand(`summon minecraft:horse 4.5 64 0.5 {NoAI:1b,Tags:["t"],equipment:{body:{id:"minecraft:iron_horse_armor",count:1,components:{"minecraft:enchantments":{"pk:fast":1}}}}}`)
	c.ExpectMobSpawn(protocol.EntityTypeHorse)
	servertest.RunTicks(t, srv, 2)
	got := srv.RunLine("attribute @e[tag=t,limit=1] minecraft:movement_speed modifier value get pack:fast/body")
	if len(got) != 1 || got[0].Translate != "commands.attribute.modifier.value.get.success" {
		t.Errorf("horse with the enchanted body item has no pack:fast modifier: %+v", got)
	}
}

const immuneBody = `{"anvil_cost":1,"description":{"text":"Immune"},"max_level":1,"weight":1,
	"min_cost":{"base":1,"per_level_above_first":0},"max_cost":{"base":50,"per_level_above_first":0},
	"slots":["body"],"supported_items":"#minecraft:enchantable/equippable",
	"effects":{"minecraft:damage_immunity":[{"effect":{},"requirements":{"type":"minecraft:damage_source_properties",
	"predicate":{"tags":[{"id":"#minecraft:is_fire","expected":true}]}}}]}}`

func TestDamageImmunityOnABodyItemBlocksDamage(t *testing.T) {
	cfg := servertest.MobTestConfig()
	cfg.LevelName = servertest.PackEnchantments(t, map[string]string{"data/pk/enchantment/immune.json": immuneBody})
	srv, c := servertest.Join(t, cfg, "Smith", servertest.OpsListing(t, "Smith"))
	servertest.HoldTicks(t, srv)
	c.ChatCommand(`summon minecraft:horse 4.5 64 0.5 {NoAI:1b,Health:30f,Tags:["t"],equipment:{body:{id:"minecraft:iron_horse_armor",count:1,components:{"minecraft:enchantments":{"pk:immune":1}}}}}`)
	c.ExpectMobSpawn(protocol.EntityTypeHorse)
	servertest.RunTicks(t, srv, 2)
	srv.RunLine("damage @e[tag=t,limit=1] 7 minecraft:on_fire")
	servertest.RunTicks(t, srv, 2)
	got := srv.RunLine("execute if entity @e[tag=t,nbt={Health:30f}]")
	if len(got) != 1 || got[0].Translate != "commands.execute.conditional.pass_count" {
		t.Errorf("horse with fire immunity on its body item was hurt by fire: %+v", got)
	}
}
