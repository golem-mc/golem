package mobs

import (
	"fmt"
	"math"
	"testing"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// TestEndermanProjectileDodge checks that projectiles in #minecraft:is_projectile
// are refused (no burn, Wither or Levitation left behind), llama spit (outside
// the tag) hurts only when it has a living owner, and arrows/tridents fly on
// without bouncing or playing a hit sound even when all teleport destinations
// are blocked.
// vanilla: Enderman.hurtServer, SmallFireball.onHitEntity, WitherSkull.onHitEntity, ShulkerBullet.onHitEntity, LlamaSpit.onHitEntity, AbstractArrow.onHitEntity, ThrownTrident.onHitEntity
func TestEndermanProjectileDodge(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
	srv.SetSpawning(false)
	srv.SetDifficulty(2)
	servertest.HoldTicks(t, srv)

	at := srv.PlayerPosition("Watcher")
	ex, ey, ez := math.Floor(at.X)+6.5, at.Y, math.Floor(at.Z)+0.5

	cleanup := func() {
		srv.RunLine("kill @e[type=!player]")
		servertest.RunTicks(t, srv, 1)
		c.Settle()
	}

	type thrownCase struct {
		name         string
		entity       string
		nbt          string
		ownerMob     string
		wantTeleport bool
		wantHealth   float64
		checkFire    bool
		forbidEffect string
	}

	for i, tc := range []thrownCase{
		{
			name:         "small_fireball",
			entity:       "minecraft:small_fireball",
			nbt:          "Motion:[0.5d,0d,0d],acceleration_power:0.1d",
			wantTeleport: true,
			wantHealth:   40,
			checkFire:    true,
		},
		{
			name:         "wither_skull",
			entity:       "minecraft:wither_skull",
			nbt:          "Motion:[0.5d,0d,0d],acceleration_power:0.1d",
			ownerMob:     "minecraft:skeleton",
			wantTeleport: true,
			wantHealth:   40,
			forbidEffect: "minecraft:wither",
		},
		{
			name:         "shulker_bullet",
			entity:       "minecraft:shulker_bullet",
			nbt:          "Motion:[0.5d,0d,0d],NoGravity:1b",
			wantTeleport: true,
			wantHealth:   40,
			forbidEffect: "minecraft:levitation",
		},
		{
			name:         "llama_spit_owned",
			entity:       "minecraft:llama_spit",
			nbt:          "Motion:[0.5d,0d,0d],NoGravity:1b",
			ownerMob:     "minecraft:llama",
			wantTeleport: false,
			wantHealth:   39,
		},
		{
			name:         "llama_spit_ownerless",
			entity:       "minecraft:llama_spit",
			nbt:          "Motion:[0.5d,0d,0d],NoGravity:1b",
			wantTeleport: false,
			wantHealth:   40,
		},
	} {
		c.Run(t, tc.name, func(t *testing.T) {
			defer cleanup()
			seed := int64(i*2 + 1)
			id := srv.SpawnMobSeeded("minecraft:enderman", ex, ey, ez, seed)
			srv.SetMobNoAI(id)
			tag := tc.nbt
			if tc.ownerMob != "" {
				ownerID := srv.SpawnMobSeeded(tc.ownerMob, ex-5, ey, ez, seed+1)
				srv.SetMobNoAI(ownerID)
				ownerUUID, ok := srv.MobUUID(ownerID)
				if !ok {
					t.Fatal("owner mob UUID not found")
				}
				owner := nbt.UUIDToIntArray(uuid.MustParse(ownerUUID))
				tag += fmt.Sprintf(",Owner:[I;%d,%d,%d,%d]", owner[0], owner[1], owner[2], owner[3])
			}
			servertest.RunTicks(t, srv, 1)

			c.ChatCommand(fmt.Sprintf(`summon %s %.2f %.2f %.2f {%s}`, tc.entity, ex-1.5, ey+1.2, ez, tag))
			c.Settle()

			switch {
			case tc.entity == "minecraft:llama_spit" && tc.wantHealth < 40:
				servertest.UntilTicks(t, srv, 40, "owned llama spit hits the enderman", func() bool {
					hp, ok := srv.MobHealth(id)
					return ok && hp < 40
				})
			case tc.entity == "minecraft:llama_spit":
				// Ownerless llama spit does not discard on hit; wait for it to fly past.
				servertest.UntilTicks(t, srv, 40, "ownerless llama spit passes the enderman", func() bool {
					for _, it := range srv.ThrownInDimension("minecraft:overworld") {
						if it.Kind == tc.entity && it.X <= ex+1 {
							return false
						}
					}
					return true
				})
			default:
				servertest.UntilTicks(t, srv, 40, tc.name+" hits the enderman", func() bool {
					for _, it := range srv.ThrownInDimension("minecraft:overworld") {
						if it.Kind == tc.entity {
							return false
						}
					}
					return true
				})
			}

			mx, my, mz, ok := srv.MobPos(id)
			if !ok {
				t.Fatal("enderman disappeared")
			}
			if tc.wantTeleport {
				if mx == ex && my == ey && mz == ez {
					t.Errorf("enderman did not teleport away from %s", tc.name)
				}
			} else if dist := math.Hypot(mx-ex, mz-ez); dist > 2 || math.Abs(my-ey) > 2 {
				t.Errorf("enderman moved from (%.2f,%.2f,%.2f) to (%.2f,%.2f,%.2f), want no dodge teleport", ex, ey, ez, mx, my, mz)
			}
			if hp, _ := srv.MobHealth(id); hp != tc.wantHealth {
				t.Errorf("enderman health = %v, want %v", hp, tc.wantHealth)
			}
			if tc.checkFire {
				if fire := srv.MobFireTicks(id); fire > 0 {
					t.Errorf("enderman Fire = %d after dodging %s, want <= 0", fire, tc.name)
				}
			}
			if tc.forbidEffect != "" {
				if dur, amp, has := srv.MobEffectOf(id, tc.forbidEffect); has {
					t.Errorf("enderman received %s (duration=%d, amp=%d) after dodging %s", tc.forbidEffect, dur, amp, tc.name)
				}
			}
		})
	}

	// Block every teleport destination by clamping the world border to a single
	// column whose floor is covered in water, 4 blocks away from the enderman.
	water, ok := registry.FindState("minecraft:water", nil)
	if !ok {
		t.Fatal("missing minecraft:water block state")
	}
	bx, by, bz := int32(math.Floor(ex))+4, int32(math.Floor(ey)), int32(math.Floor(ez))
	for dx := int32(-1); dx <= 1; dx++ {
		for dz := int32(-1); dz <= 1; dz++ {
			srv.SetBlock(bx+dx, by, bz+dz, water)
		}
	}
	srv.RunLine(fmt.Sprintf("worldborder center %.1f %.1f", float64(bx)+0.5, float64(bz)+0.5))
	srv.RunLine("worldborder set 1")
	t.Cleanup(func() {
		srv.RunLine("worldborder set 59999968")
	})

	for i, tc := range []struct {
		name    string
		entity  string
		trident bool
	}{
		{name: "blocked_arrow", entity: "minecraft:arrow"},
		{name: "blocked_trident", entity: "minecraft:trident", trident: true},
	} {
		c.Run(t, tc.name, func(t *testing.T) {
			defer cleanup()
			id := srv.SpawnMobSeeded("minecraft:enderman", ex, ey, ez, int64(20+i))
			srv.SetMobNoAI(id)
			servertest.RunTicks(t, srv, 1)
			c.Settle()

			c.ChatCommand(fmt.Sprintf(`summon %s %.2f %.2f %.2f {Motion:[1.0d,0d,0d],NoGravity:1b}`, tc.entity, ex-1.5, ey+1.2, ez))
			c.Settle()

			servertest.UntilTicks(t, srv, 20, tc.name+" passes or reverses at the enderman", func() bool {
				arrows := srv.ArrowsInDimension("minecraft:overworld")
				return len(arrows) == 0 || arrows[0].X > ex+1 || arrows[0].VX < 0
			})

			mx, my, mz, ok := srv.MobPos(id)
			if !ok {
				t.Fatal("enderman disappeared")
			}
			if mx != ex || my != ey || mz != ez {
				t.Errorf("enderman teleported from (%.2f,%.2f,%.2f) to (%.2f,%.2f,%.2f) with all destinations blocked", ex, ey, ez, mx, my, mz)
			}
			if hp, _ := srv.MobHealth(id); hp != 40 {
				t.Errorf("enderman health = %v, want 40", hp)
			}
			arrows := srv.ArrowsInDimension("minecraft:overworld")
			if len(arrows) != 1 {
				t.Fatalf("arrows in dimension = %d, want 1 continuing in flight", len(arrows))
			}
			if arrows[0].VX <= 0 || arrows[0].X <= ex {
				t.Errorf("%s after refused hit: X=%.2f VX=%.2f, want X>%.2f and VX>0 (continuing forward)", tc.name, arrows[0].X, arrows[0].VX, ex)
			}
			heard, _, _ := servertest.CollectSoundsSettled(c)
			if got := servertest.CountSounds(heard, "minecraft:item.trident.hit", protocol.SoundCategoryNeutral); got != 0 {
				t.Errorf("%s played %d item.trident.hit sound(s), want 0", tc.name, got)
			}
			if tc.trident {
				replies := srv.RunLine("data get entity @e[type=minecraft:trident,limit=1] DealtDamage")
				if len(replies) != 1 || replies[0].Translate != "commands.data.entity.query" || len(replies[0].With) != 2 || replies[0].With[1].Plain() != "1b" {
					t.Errorf("trident DealtDamage reply = %+v, want 1b (spent)", replies)
				}
			}
		})
	}
}
