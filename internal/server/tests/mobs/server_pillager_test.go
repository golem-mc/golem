package mobs

import (
	"fmt"
	"maps"
	"math"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const pillagerKind = "minecraft:pillager"

func TestAPillagerIsBornWithACrossbow(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.HostileTestConfig(), "Target")
	servertest.HoldTicks(t, srv)
	id := srv.SpawnMob(pillagerKind, 40.5, 64, 40.5)
	crossbow, _ := registry.ItemID("minecraft:crossbow")
	if got := srv.MobHand(id); got.ItemID != crossbow {
		t.Errorf("main hand = item %d, want the crossbow %d", got.ItemID, crossbow)
	}
	if hp, _ := srv.MobHealth(id); hp != 24 {
		t.Errorf("health = %v, want 24", hp)
	}
}

func TestAPillagerChargesAndShootsFromRange(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.HostileTestConfig())
	srv.SetDifficulty(rules.DifficultyHard)
	srv.SetDayTime(18000)
	c := connect().Join("Target")
	servertest.HoldTicks(t, srv)
	id := srv.SpawnMob(pillagerKind, 6.5, 64, 4.5)
	var charged, hurt bool
	var hurtDist float64
	pumpTicks(c, srv, 600, servertest.HostileSkip, func(pid int32, data []byte) bool {
		if ch, _, _ := srv.MobCrossbow(id); ch {
			charged = true
		}
		if pid == protocol.IDPlaySetHealth {
			if h := servertest.ExpectHealthReport(c, data); h.Health < 20 {
				hurt = true
				x, _, z, _ := srv.MobPos(id)
				hurtDist = math.Hypot(x-0.5, z-0.5)
				return true
			}
		}
		return false
	})
	if !charged {
		t.Error("the pillager never charged its crossbow")
	}
	if !hurt {
		t.Fatal("the pillager never hurt the player")
	}
	if hurtDist < 3 {
		t.Errorf("the pillager was %.1f blocks away at the hit, want it shooting from range", hurtDist)
	}
}

func TestAPillagerShowsItsChargeAndShootsPiercingCrossbowArrows(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.HostileTestConfig())
	srv.SetDifficulty(rules.DifficultyHard)
	srv.SetDayTime(18000)
	c := connect().Join("Target")
	servertest.HoldTicks(t, srv)
	id := srv.SpawnMob(pillagerKind, 6.5, 64, 4.5)
	crossbow, _ := registry.ItemID("minecraft:crossbow")
	piercing, _ := registry.EnchantmentID("minecraft:piercing")
	srv.SetMobHand(id, protocol.ItemStack{ItemID: crossbow, Count: 1, Enchantments: map[int32]int32{piercing: 3}})
	expectPillagerCrossbowCharge(t, c, srv, id, protocol.EntityFlagHandActive)
	expectPillagerCrossbowArrow(t, c, srv, 3)
}

func TestPillagerOffhandCrossbow(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, main, off string
		handFlags       uint8
		pierce          int32
		chargeTicks     int
		mainDamage      int32
		offDamage       int32
		breaks          bool
	}{
		{
			name: "off hand only", handFlags: protocol.EntityFlagHandActive | protocol.EntityFlagActiveHandOff,
			off:    `{id:"minecraft:crossbow",count:1,components:{"minecraft:enchantments":{"minecraft:piercing":3,"minecraft:quick_charge":3}}}`,
			pierce: 3, offDamage: 1, chargeTicks: 10, // Quick Charge III: 1.25 s minus 0.75 s.
		},
		{
			name: "both hands", handFlags: protocol.EntityFlagHandActive,
			main:   `,mainhand:{id:"minecraft:crossbow",count:1,components:{"minecraft:enchantments":{"minecraft:piercing":2}}}`,
			off:    `{id:"minecraft:crossbow",count:1,components:{"minecraft:enchantments":{"minecraft:piercing":3}}}`,
			pierce: 2, mainDamage: 1,
		},
		{
			name: "off hand breaks", handFlags: protocol.EntityFlagHandActive | protocol.EntityFlagActiveHandOff,
			off:    `{id:"minecraft:crossbow",count:1,components:{"minecraft:enchantments":{"minecraft:piercing":3},"minecraft:max_damage":1}}`,
			pierce: 3, breaks: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := servertest.HostileTestConfig()
			cfg.GameMode = "creative"
			srv, c := servertest.Join(t, cfg, "Observer")
			servertest.HoldTicks(t, srv)
			srv.SetDifficulty(rules.DifficultyNormal)
			srv.RunLine(`summon minecraft:villager 2.5 64 0.5 {NoAI:1b}`)
			srv.RunLine(fmt.Sprintf(`summon minecraft:pillager 6.5 64 0.5 {PersistenceRequired:1b,equipment:{offhand:%s%s},attributes:[{id:"minecraft:movement_speed",base:0.0d}]}`, tc.off, tc.main))
			var id, villager int32
			if !c.ReadTicks(srv, 0, func(pid int32, data []byte) bool {
				if pid != protocol.IDPlaySpawnEntity {
					return false
				}
				r := protocol.NewReader(data)
				entityID := r.ReadVarInt()
				r.ReadUUID()
				switch r.ReadVarInt() {
				case protocol.EntityTypeVillager:
					villager = entityID
				case protocol.EntityTypePillager:
					id = entityID
				}
				return id != 0 && villager != 0
			}) {
				t.Fatal("the summoned villager and pillager did not both spawn")
			}

			expectPillagerCrossbowCharge(t, c, srv, id, tc.handFlags)
			if tc.chargeTicks > 0 {
				servertest.RunTicks(t, srv, tc.chargeTicks-1)
				if len(srv.MobOffHand(id).ChargedProjectiles()) != 0 {
					t.Fatal("the off-hand crossbow loaded before its charge ended")
				}
				servertest.RunTicks(t, srv, 1)
				if got := srv.MobOffHand(id).ChargedProjectiles(); len(got) != 1 || registry.Item(got[0].ItemID) != registry.ItemArrow {
					t.Fatalf("off-hand crossbow held %v at the end of its charge, want one arrow", got)
				}
			}
			if tc.breaks {
				if !c.ReadTicks(srv, 80, func(pid int32, data []byte) bool {
					if pid != protocol.IDPlayEntityEvent {
						return false
					}
					r := protocol.NewReader(data)
					return r.ReadI32() == id && r.ReadU8() == protocol.EntityStatusBreakOffHand
				}) {
					t.Fatal("no off-hand break event on the pillager's first shot")
				}
			}
			expectPillagerCrossbowArrow(t, c, srv, tc.pierce)
			main, off := srv.MobHand(id), srv.MobOffHand(id)
			if main.Empty() != (tc.main == "") || main.Damage != tc.mainDamage {
				t.Errorf("main hand = item %d with damage %d, want empty=%v and damage %d", main.ItemID, main.Damage, tc.main == "", tc.mainDamage)
			}
			if off.Empty() != tc.breaks || off.Damage != tc.offDamage {
				t.Errorf("off hand = item %d with damage %d, want empty=%v and damage %d", off.ItemID, off.Damage, tc.breaks, tc.offDamage)
			}
			servertest.UntilTicks(t, srv, 10, "the pillager's arrow to hurt the villager", func() bool {
				health, ok := srv.MobHealth(villager)
				return ok && health < 20
			})
		})
	}
}

func expectPillagerCrossbowCharge(t *testing.T, c *servertest.Client, srv *server.Server, id int32, handFlags uint8) {
	t.Helper()
	var hand uint8
	if !c.ReadTicks(srv, 60, func(pid int32, data []byte) bool {
		if pid != protocol.IDPlayEntityMetadata {
			return false
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != id {
			return false
		}
		entries, ok := servertest.ReadMetadata(r)
		if !ok {
			return false
		}
		if e := servertest.MetaOf(entries, protocol.MetadataIndexHandState); e != nil {
			hand = e.ByteVal
		}
		e := servertest.MetaOf(entries, protocol.MetadataIndexPillagerCharging)
		return e != nil && e.FlagVal
	}) {
		t.Fatal("no metadata set the pillager's charging flag within 60 ticks")
	}
	if hand != handFlags {
		t.Errorf("charging hand flags = %#x, want %#x", hand, handFlags)
	}
}

func expectPillagerCrossbowArrow(t *testing.T, c *servertest.Client, srv *server.Server, pierce int32) {
	t.Helper()
	arrows := srv.ArrowsInDimension(world.DimensionName)
	if len(arrows) == 0 {
		if !servertest.ASpawnOfWithinTicks(c, srv, 80, protocol.EntityTypeArrow) {
			t.Fatal("the pillager never shot within 80 ticks of charging")
		}
		arrows = srv.ArrowsInDimension(world.DimensionName)
	}
	if len(arrows) != 1 {
		t.Fatalf("pillager arrows = %d, want one first shot", len(arrows))
	}
	if a := arrows[0]; !a.CrossbowHit || a.PierceLevel != pierce {
		t.Errorf("arrow crossbowHit=%v pierce=%d, want true and %d", a.CrossbowHit, a.PierceLevel, pierce)
	}
}

func TestPillagerFiresHeldAmmo(t *testing.T) {
	t.Parallel()
	const crossbow = `{id:"minecraft:crossbow",count:1`
	for _, tc := range []struct {
		name, mainhand, offhand string
		loaded                  registry.Item
		offCount                int32
		effect                  string
		shot                    int32 // spawn type of the first projectile
		firework                bool
		pickups                 map[string]int
		broken                  bool
		burns                   bool
	}{
		{name: "spectral arrow", mainhand: crossbow + `}`, offhand: `{id:"minecraft:spectral_arrow",count:8}`,
			loaded: registry.ItemSpectralArrow, offCount: 7, effect: "minecraft:glowing", shot: protocol.EntityTypeSpectralArrow},
		{name: "preloaded tipped arrow",
			mainhand: crossbow + `,components:{"minecraft:charged_projectiles":[{id:"minecraft:tipped_arrow",count:1,components:{"minecraft:potion_contents":{potion:"minecraft:poison"}}}]}}`,
			loaded:   registry.ItemTippedArrow, effect: "minecraft:poison", shot: protocol.EntityTypeArrow},
		{name: "preloaded rocket",
			mainhand: crossbow + `,components:{"minecraft:charged_projectiles":[{id:"minecraft:firework_rocket",count:1}]}}`,
			loaded:   registry.ItemFireworkRocket, firework: true, shot: protocol.EntityTypeFireworkRocket},
		{name: "rocket in hand", mainhand: crossbow + `}`, offhand: `{id:"minecraft:firework_rocket",count:3}`,
			loaded: registry.ItemFireworkRocket, offCount: 2, firework: true, shot: protocol.EntityTypeFireworkRocket},
		{name: "no ammunition", mainhand: crossbow + `}`, loaded: registry.ItemArrow, shot: protocol.EntityTypeArrow},
		{name: "flame ammunition", mainhand: crossbow + `}`,
			offhand: `{id:"minecraft:spectral_arrow",count:2,components:{"minecraft:enchantments":{"minecraft:flame":1}}}`,
			loaded:  registry.ItemSpectralArrow, offCount: 1, shot: protocol.EntityTypeSpectralArrow, burns: true},
		{name: "rocket breaks the crossbow",
			mainhand: crossbow + `,components:{"minecraft:max_damage":10,"minecraft:damage":7,"minecraft:charged_projectiles":[{id:"minecraft:firework_rocket",count:1}]}}`,
			loaded:   registry.ItemFireworkRocket, firework: true, shot: protocol.EntityTypeFireworkRocket, broken: true},
		{name: "multishot with one arrow",
			mainhand: crossbow + `,components:{"minecraft:enchantments":{"minecraft:multishot":1}}}`, offhand: `{id:"minecraft:spectral_arrow",count:1}`,
			loaded: registry.ItemSpectralArrow, shot: protocol.EntityTypeSpectralArrow,
			pickups: map[string]int{"disallowed": 1, "creative": 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := servertest.HostileTestConfig()
			cfg.GameMode = "creative"
			cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
			srv, c := servertest.Join(t, cfg, "Observer")
			servertest.HoldTicks(t, srv)
			srv.SetDifficulty(rules.DifficultyHard)
			srv.RunLine(`summon minecraft:villager 2.5 64 0.5 {NoAI:1b,Health:100f,attributes:[{id:"minecraft:max_health",base:100.0d}]}`)
			equip := `mainhand:` + tc.mainhand
			if tc.offhand != "" {
				equip += `,offhand:` + tc.offhand
			}
			srv.RunLine(fmt.Sprintf(`summon minecraft:pillager 6.5 64 0.5 {PersistenceRequired:1b,equipment:{%s},attributes:[{id:"minecraft:movement_speed",base:0.0d}]}`, equip))
			var id, villager int32
			if !c.ReadTicks(srv, 0, func(pid int32, data []byte) bool {
				if pid != protocol.IDPlaySpawnEntity {
					return false
				}
				entityID, kind := servertest.SpawnEntityHead(data)
				switch kind {
				case protocol.EntityTypeVillager:
					villager = entityID
				case protocol.EntityTypePillager:
					id = entityID
				}
				return id != 0 && villager != 0
			}) {
				t.Fatal("the summoned villager and pillager did not both spawn")
			}
			if strings.Contains(tc.mainhand, "charged_projectiles") {
				got := srv.MobHand(id).ChargedProjectiles()
				if len(got) != 1 || registry.Item(got[0].ItemID) != tc.loaded {
					t.Fatalf("preloaded crossbow = %v, want one %v", got, tc.loaded)
				}
			} else {
				servertest.UntilTicks(t, srv, 120, "the pillager to load its crossbow", func() bool {
					return len(srv.MobHand(id).ChargedProjectiles()) > 0
				})
				got := srv.MobHand(id).ChargedProjectiles()
				if registry.Item(got[0].ItemID) != tc.loaded {
					t.Errorf("loaded item %d, want %v", got[0].ItemID, tc.loaded)
				}
				if tc.offhand != "" {
					if off := srv.MobOffHand(id); off.Count != tc.offCount {
						t.Errorf("off-hand count = %d, want %d", off.Count, tc.offCount)
					}
				}
			}
			if !servertest.ASpawnOfWithinTicks(c, srv, 120, tc.shot) {
				t.Fatalf("the pillager never shot a projectile of type %d", tc.shot)
			}
			if tc.broken && !srv.MobHand(id).Empty() {
				t.Errorf("crossbow after the shot = %v, want broken", srv.MobHand(id))
			}
			if tc.firework && srv.FireworkCount() == 0 {
				t.Error("no rocket in the world")
			}
			if tc.pickups != nil {
				got := map[string]int{}
				for _, a := range srv.ArrowsInDimension(world.DimensionName) {
					got[a.Pickup]++
				}
				if !maps.Equal(got, tc.pickups) {
					t.Errorf("arrow pickups = %v, want %v", got, tc.pickups)
				}
			}
			if tc.burns {
				servertest.UntilTicks(t, srv, 60, "the shot to set the villager alight", func() bool {
					return srv.MobFireTicks(villager) > 0
				})
			}
			if tc.effect == "" {
				return
			}
			servertest.UntilTicks(t, srv, 60, "the shot to give the villager "+tc.effect, func() bool {
				_, _, ok := srv.MobEffectOf(villager, tc.effect)
				return ok
			})
		})
	}
}

func TestAPillagersRocketFliesFromTheTickAfterItsShot(t *testing.T) {
	t.Parallel()
	cfg := servertest.HostileTestConfig()
	cfg.GameMode = "creative"
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, _ := servertest.Join(t, cfg, "Observer")
	servertest.HoldTicks(t, srv)
	srv.SetDifficulty(rules.DifficultyHard)
	srv.RunLine(`summon minecraft:villager 2.5 64 0.5 {NoAI:1b}`)
	srv.RunLine(`summon minecraft:pillager 6.5 64 0.5 {PersistenceRequired:1b,equipment:{mainhand:{id:"minecraft:crossbow",count:1,components:{"minecraft:charged_projectiles":[{id:"minecraft:firework_rocket",count:1,components:{"minecraft:enchantments":{"minecraft:flame":1}}}]}}},attributes:[{id:"minecraft:movement_speed",base:0.0d}]}`)
	servertest.UntilTicks(t, srv, 120, "the pillager to shoot its rocket", func() bool { return srv.FireworkCount() > 0 })
	if got := savedField(t, srv, "firework_rocket", "Life"); got != "0" {
		t.Errorf("Life on the shot tick = %s, want 0", got)
	}
	if got := savedField(t, srv, "firework_rocket", "Fire"); got != "2000s" {
		t.Errorf("Fire on the shot tick = %s, want 2000s", got)
	}
	servertest.RunTicks(t, srv, 1)
	if got := savedField(t, srv, "firework_rocket", "Life"); got != "1" {
		t.Errorf("Life one tick later = %s, want 1", got)
	}
	if got := savedField(t, srv, "firework_rocket", "Fire"); got != "1999s" {
		t.Errorf("Fire one tick later = %s, want 1999s", got)
	}
}
