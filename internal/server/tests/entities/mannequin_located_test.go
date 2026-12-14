package entities

import (
	"fmt"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

const (
	periodicTickBoots = `{"anvil_cost":1,"description":{"text":"Periodic"},"max_level":1,"weight":1,
		"min_cost":{"base":1,"per_level_above_first":0},"max_cost":{"base":50,"per_level_above_first":0},
		"slots":["feet"],"supported_items":"#minecraft:enchantable/foot_armor",
		"effects":{"minecraft:tick":[{"effect":{"type":"minecraft:replace_block","offset":[0,-1,0],
		"block_state":{"type":"minecraft:simple","state":{"id":"minecraft:gold_block"}}},
		"requirements":{"type":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:periodic_tick":5}}}]}}`
	movingTickBoots = `{"anvil_cost":1,"description":{"text":"Moving"},"max_level":1,"weight":1,
		"min_cost":{"base":1,"per_level_above_first":0},"max_cost":{"base":50,"per_level_above_first":0},
		"slots":["feet"],"supported_items":"#minecraft:enchantable/foot_armor",
		"effects":{"minecraft:tick":[{"effect":{"type":"minecraft:replace_block","offset":[0,-1,0],
		"block_state":{"type":"minecraft:simple","state":{"id":"minecraft:emerald_block"}}},
		"requirements":{"type":"minecraft:entity_properties","entity":"this",
		"predicate":{"minecraft:movement":{"horizontal_speed":{"min":1e-5}}}}}]}}`
)

func mannequinBoots(enchant string) string {
	return `{Tags:["t"],equipment:{feet:{id:"minecraft:leather_boots",count:1,components:{"minecraft:enchantments":{"minecraft:` + enchant + `}}}}}`
}

func TestMannequinSoulSpeedBootsSpeedItUpOnSoulSand(t *testing.T) {
	t.Parallel()
	srv, c := joinMannequinOp(t, "SoulMan")
	srv.RunLine("fill 3 63 3 8 63 8 soul_sand")
	srv.RunLine("fill 12 63 3 16 63 8 stone")
	srv.RunLine("summon mannequin 5.5 64 5.5 " + mannequinBoots(`soul_speed":3`))
	servertest.RunTicks(t, srv, 5)
	const speed = "@e[tag=t,limit=1]"
	if got := equipAttrValue(t, c, speed, "minecraft:movement_speed"); got != "0.761499997973442" {
		t.Errorf("movement speed on soul sand = %s, want 0.761499997973442", got)
	}
	srv.RunLine("tp " + speed + " 14.5 64 5.5")
	servertest.RunTicks(t, srv, 3)
	if got := equipAttrValue(t, c, speed, "minecraft:movement_speed"); got != "0.7" {
		t.Errorf("movement speed on stone = %s, want 0.7", got)
	}
}

func TestMannequinFrostWalkerBootsFreezeWaterAlongTheirPath(t *testing.T) {
	t.Parallel()
	srv, c := joinMannequinOp(t, "FrostMan")
	srv.RunLine("fill 3 63 3 14 63 6 water")
	srv.RunLine("fill 1 63 3 2 63 6 stone")
	srv.RunLine("summon mannequin 1.5 64 4.5 " + mannequinBoots(`frost_walker":2`))
	servertest.RunTicks(t, srv, 3)
	for x := 2; x <= 8; x++ {
		srv.RunLine(fmt.Sprintf("tp @e[tag=t,limit=1] %d.5 64 4.5", x))
		servertest.RunTicks(t, srv, 1)
	}
	got := standCommandText(t, c, "fill 3 63 3 14 63 6 water replace frosted_ice", "commands.fill.success").With[0].Plain()
	if got == "0" || strings.Contains(got, "No") {
		t.Errorf("frosted ice filled back = %s, want some", got)
	}
}

func TestMannequinAndArmorStandTickEffectPredicates(t *testing.T) {
	cfg := mannequinConfig()
	cfg.LevelName = servertest.PackEnchantments(t, map[string]string{
		"data/pk/enchantment/periodic.json": periodicTickBoots,
		"data/pk/enchantment/moving.json":   movingTickBoots,
	})
	srv, _ := servertest.Join(t, cfg, "TickPred", servertest.OpsListing(t, "TickPred"))
	servertest.HoldTicks(t, srv)
	stone := registry.BlockStone.DefaultState()
	gold := registry.BlockGoldBlock.DefaultState()
	emerald := registry.BlockEmeraldBlock.DefaultState()

	for _, kind := range []string{"mannequin", "armor_stand"} {
		t.Run(kind, func(t *testing.T) {
			srv.RunLine("setblock 5 63 5 stone")
			srv.RunLine(fmt.Sprintf(`summon %s 5.5 64 5.5 {Tags:["periodic"],equipment:{feet:{id:"minecraft:leather_boots",count:1,components:{"minecraft:enchantments":{"pk:periodic":1}}}}}`, kind))
			for tick := 1; tick <= 10; tick++ {
				servertest.RunTicks(t, srv, 1)
				want := stone
				if tick%5 == 0 {
					want = gold
				}
				if got := srv.BlockAt(5, 63, 5); got != want {
					t.Errorf("tick %d: block under periodic %s = %s, want %s", tick, kind, registry.BlockOf(got).Name(), registry.BlockOf(want).Name())
				}
				srv.RunLine("setblock 5 63 5 stone")
			}
			srv.RunLine("kill @e[tag=periodic]")

			srv.RunLine("fill 10 63 5 18 63 5 stone")
			srv.RunLine(fmt.Sprintf(`summon %s 10.5 64 5.5 {Tags:["mover"],equipment:{feet:{id:"minecraft:leather_boots",count:1,components:{"minecraft:enchantments":{"pk:moving":1}}}}}`, kind))
			servertest.RunTicks(t, srv, 3)
			if got := srv.BlockAt(10, 63, 5); got != stone {
				t.Errorf("stationary %s triggered moving effect: got %s", kind, registry.BlockOf(got).Name())
			}
			srv.RunLine(`data merge entity @e[tag=mover,limit=1] {Motion:[0.5d,0.0d,0.0d]}`)
			servertest.RunTicks(t, srv, 1)
			if got := srv.BlockAt(10, 63, 5); got != emerald {
				t.Errorf("moving %s did not trigger moving effect: got %s, want emerald_block", kind, registry.BlockOf(got).Name())
			}
			servertest.RunTicks(t, srv, 20)
			srv.RunLine("fill 10 63 5 18 63 5 stone")
			servertest.RunTicks(t, srv, 2)
			for x := int32(10); x <= 18; x++ {
				if got := srv.BlockAt(x, 63, 5); got != stone {
					t.Errorf("stopped %s triggered moving effect at x=%d: got %s", kind, x, registry.BlockOf(got).Name())
				}
			}
			srv.RunLine("kill @e[tag=mover]")
		})
	}
}
