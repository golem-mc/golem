package entities

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// projectileFire summons the entity with the NBT at (5.5, 64, 5.5), runs two
// ticks and reads back its Fire and whether a metadata packet set the on-fire
// bit; gone is true when `data get` finds nothing.
func projectileFire(t *testing.T, id, nbtText string, lava bool) (fire int, flagged, gone bool) {
	t.Helper()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
	servertest.HoldTicks(t, srv)
	if lava {
		srv.SetBlock(5, 64, 5, registry.BlockLava.DefaultState())
	}
	c.ChatCommand(`summon minecraft:` + id + ` 5.5 64.2 5.5 ` + nbtText)
	// The summon's reply says the body exists before any tick is counted.
	c.SettleAndCollect(func(int32, []byte) {})
	servertest.RunTicks(t, srv, 2)
	c.SettleAndCollect(func(pid int32, data []byte) {
		if pid != protocol.IDPlayEntityMetadata {
			return
		}
		r := protocol.NewReader(data)
		r.ReadVarInt()
		entries, _ := servertest.ReadMetadata(r)
		for _, e := range entries {
			if e.Index == protocol.MetadataIndexEntityFlags && e.ByteVal&protocol.EntityFlagOnFire != 0 {
				flagged = true
			}
		}
	})
	c.ChatCommand(`data get entity @e[type=minecraft:` + id + `,limit=1] Fire`)
	var reply protocol.Text
	c.SettleAndCollect(func(pid int32, data []byte) {
		if pid == protocol.IDPlaySystemChat {
			reply, _ = protocol.ReadText(protocol.NewReader(data))
		}
	})
	if namesTranslation(reply, "commands.data.entity.query") {
		fire, _ = strconv.Atoi(strings.TrimSuffix(reply.With[1].Plain(), "s"))
		return fire, flagged, false
	}
	return 0, flagged, true
}

// vanilla: AbstractHurtingProjectile.tick, Entity.baseTick
func TestASmallFireballBurnsEveryTick(t *testing.T) {
	t.Parallel()
	fire, flagged, gone := projectileFire(t, "small_fireball", `{Motion:[0d,0d,0.1d]}`, false)
	if gone || fire != 20 || !flagged {
		t.Fatalf("Fire = %d (flag sent %v, gone %v), want 20 with the on-fire bit sent", fire, flagged, gone)
	}
}

// vanilla: AbstractHurtingProjectile.tick, Entity.igniteForTicks
func TestFireballIgnitionClearsFrozenTicks(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"fireball", "small_fireball"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
			servertest.HoldTicks(t, srv)
			standCommandText(t, c, `summon `+kind+` 5.5 68 5.5 {Fire:50s,TicksFrozen:30,NoGravity:1b}`, "commands.summon.success")
			query := `data get entity @e[type=` + kind + `,limit=1] `
			frozen := standCommandText(t, c, query+"TicksFrozen", "commands.data.entity.query").With[1].Plain()
			if frozen != "30" {
				t.Fatalf("TicksFrozen before the first tick = %q, want 30", frozen)
			}

			servertest.RunTicks(t, srv, 1)
			fire := standCommandText(t, c, query+"Fire", "commands.data.entity.query").With[1].Plain()
			if fire != "49s" {
				t.Errorf("Fire after one tick = %q, want 49s", fire)
			}
			standCommandText(t, c, query+"TicksFrozen", "arguments.nbtpath.nothing_found")
		})
	}
}

func TestFireballsDouseSilently(t *testing.T) {
	t.Parallel()
	for _, medium := range []string{"water", "rain"} {
		t.Run(medium, func(t *testing.T) {
			srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
			servertest.HoldTicks(t, srv)
			kinds := []string{"small_fireball", "fireball"}
			if medium == "rain" {
				c.ChatCommand("weather rain")
				c.ExpectCommandFeedback("commands.weather.set.rain")
				servertest.DrainWeather(c, srv, 25)
			} else {
				kinds = append(kinds, "snowball")
			}

			const firstX = 4
			for i, kind := range kinds {
				x := firstX + i*2
				if medium == "water" {
					srv.SetBlock(int32(x), 64, 5, registry.BlockWater.DefaultState())
				}
				standCommandText(t, c, fmt.Sprintf(`summon %s %d.5 64.2 5.5 {Fire:50s,NoGravity:1b,Motion:[0d,0d,0d]}`, kind, x), "commands.summon.success")
			}

			sounds, _, _ := servertest.CollectSoundsTicks(c, srv, 1)
			extinguishes := map[int32]int{}
			for _, sound := range sounds {
				if sound.Name == "minecraft:entity.generic.extinguish_fire" {
					extinguishes[sound.X]++
				}
			}
			for i, kind := range kinds {
				x := int32((firstX+i*2)*8 + 4)
				if kind == "snowball" {
					if got := extinguishes[x]; got != 1 {
						t.Errorf("snowball extinguish sounds = %d, want 1", got)
					}
					continue
				}
				if got := extinguishes[x]; got != 0 {
					t.Errorf("%s extinguish sounds = %d, want 0", kind, got)
				}
				query := `data get entity @e[type=` + kind + `,limit=1] Fire`
				if fire := standCommandText(t, c, query, "commands.data.entity.query").With[1].Plain(); fire != "20s" {
					t.Errorf("%s Fire after one tick = %q, want 20s", kind, fire)
				}
			}
		})
	}
}

// vanilla: LavaFluid.entityInside, Entity.lavaIgnite
func TestAProjectileInLavaIsSetAlight(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"ender_pearl", "wind_charge"} {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			fire, flagged, gone := projectileFire(t, id, `{NoGravity:1b}`, true)
			if gone || fire < 290 || fire > 300 {
				t.Fatalf("Fire = %d (gone %v), want about 299", fire, gone)
			}
			if id == "ender_pearl" && !flagged {
				t.Fatal("no metadata set the on-fire bit")
			}
		})
	}
}

// vanilla: LavaFluid.entityInside, ShulkerBullet.hurtServer
func TestAShulkerBulletInLavaIsDestroyed(t *testing.T) {
	t.Parallel()
	if _, _, gone := projectileFire(t, "shulker_bullet", `{NoGravity:1b}`, true); !gone {
		t.Fatal("shulker bullet survived lava")
	}
}

// vanilla: LavaFluid.entityInside
func TestAFallingBlockInLavaIsSetAlight(t *testing.T) {
	t.Parallel()
	fire, _, gone := projectileFire(t, "falling_block", `{BlockState:{Name:"minecraft:sand"},NoGravity:1b,Time:1}`, true)
	if gone || fire < 290 {
		t.Fatalf("Fire = %d (gone %v), want about 300", fire, gone)
	}
}

func TestAShulkerBulletAndWitherSkullDropFireInClearAir(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance = config.MinDistance
	cfg.SimulationDistance = config.MinDistance
	srv, c := servertest.Join(t, cfg, "Watcher", servertest.OpsListing(t, "Watcher"))
	servertest.HoldTicks(t, srv)
	c.ChatCommand(`summon minecraft:shulker_bullet 5.5 64.2 5.5 {Fire:50s,NoGravity:1b}`)
	bulletID := c.AwaitSpawn(protocol.EntityTypeShulkerBullet).EntityID
	c.ChatCommand(`summon minecraft:wither_skull 5.5 64.2 5.5 {Fire:50s,NoGravity:1b}`)
	skullID := c.AwaitSpawn(protocol.EntityTypeWitherSkull).EntityID
	checkFire := func(step int, want string) {
		t.Helper()
		for _, kind := range []string{"shulker_bullet", "wither_skull"} {
			cmd := `data get entity @e[type=minecraft:` + kind + `,limit=1] Fire`
			if got := standCommandText(t, c, cmd, "commands.data.entity.query").With[1].Plain(); got != want {
				t.Errorf("%s Fire after %d ticks = %q, want %q", kind, step, got, want)
			}
		}
	}
	checkFlags := func(step int, wantBulletOnFire bool) {
		t.Helper()
		bulletFlagsSeen := false
		c.SettleAndCollect(func(pid int32, data []byte) {
			if pid != protocol.IDPlayEntityMetadata {
				return
			}
			r := protocol.NewReader(data)
			id := r.ReadVarInt()
			flags, ok := servertest.ReadEntityFlags(r)
			if !ok {
				return
			}
			onFire := flags&protocol.EntityFlagOnFire != 0
			switch id {
			case bulletID:
				bulletFlagsSeen = true
				if onFire != wantBulletOnFire {
					t.Errorf("shulker bullet on-fire bit on tick %d = %t, want %t", step, onFire, wantBulletOnFire)
				}
			case skullID:
				if onFire {
					t.Errorf("wither skull set the on-fire bit on tick %d", step)
				}
			}
		})
		if !bulletFlagsSeen {
			t.Errorf("shulker bullet sent no entity flags on tick %d", step)
		}
	}

	checkFire(0, "50s")
	servertest.RunTicks(t, srv, 1)
	checkFlags(1, true)
	checkFire(1, "0s")
	servertest.RunTicks(t, srv, 1)
	checkFlags(2, false)
}
