package mobs

import (
	"fmt"
	"math"
	"testing"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

// TestEndermanProjectileDodge checks that projectiles in #minecraft:is_projectile
// are refused (no burn, Wither or Levitation left behind), while llama spit
// (outside the tag) hurts the enderman without triggering a dodge teleport.
// vanilla: Enderman.hurtServer, SmallFireball.onHitEntity, WitherSkull.onHitEntity, ShulkerBullet.onHitEntity, LlamaSpit.onHitEntity
func TestEndermanProjectileDodge(t *testing.T) {
	t.Parallel()

	t.Run("small_fireball", func(t *testing.T) {
		t.Parallel()
		srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
		srv.SetSpawning(false)
		servertest.HoldTicks(t, srv)

		at := srv.PlayerPosition("Watcher")
		ex, ey, ez := math.Floor(at.X)+6.5, at.Y, math.Floor(at.Z)+0.5
		id := srv.SpawnMobSeeded("minecraft:enderman", ex, ey, ez, 1)
		srv.SetMobNoAI(id)
		servertest.RunTicks(t, srv, 1)

		c.ChatCommand(fmt.Sprintf(`summon minecraft:small_fireball %.2f %.2f %.2f {Motion:[0.5d,0d,0d],acceleration_power:0.1d}`, ex-1.5, ey+1.2, ez))
		c.Settle()

		servertest.UntilTicks(t, srv, 40, "small fireball hits the enderman", func() bool {
			for _, it := range srv.ThrownInDimension("minecraft:overworld") {
				if it.Kind == "minecraft:small_fireball" {
					return false
				}
			}
			return true
		})

		mx, my, mz, ok := srv.MobPos(id)
		if !ok {
			t.Fatal("enderman disappeared")
		}
		if mx == ex && my == ey && mz == ez {
			t.Error("enderman did not teleport away from small fireball")
		}
		if hp, _ := srv.MobHealth(id); hp != 40 {
			t.Errorf("enderman health = %v, want 40", hp)
		}
		if fire := srv.MobFireTicks(id); fire > 0 {
			t.Errorf("enderman Fire = %d after dodging small fireball, want <= 0", fire)
		}
	})

	t.Run("wither_skull", func(t *testing.T) {
		t.Parallel()
		srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
		srv.SetSpawning(false)
		srv.SetDifficulty(2)
		servertest.HoldTicks(t, srv)

		at := srv.PlayerPosition("Watcher")
		ex, ey, ez := math.Floor(at.X)+6.5, at.Y, math.Floor(at.Z)+0.5
		id := srv.SpawnMobSeeded("minecraft:enderman", ex, ey, ez, 2)
		srv.SetMobNoAI(id)
		ownerID := srv.SpawnMobSeeded("minecraft:skeleton", ex-5, ey, ez, 3)
		srv.SetMobNoAI(ownerID)
		ownerUUID, ok := srv.MobUUID(ownerID)
		if !ok {
			t.Fatal("owner mob UUID not found")
		}
		owner := nbt.UUIDToIntArray(uuid.MustParse(ownerUUID))
		servertest.RunTicks(t, srv, 1)

		c.ChatCommand(fmt.Sprintf(`summon minecraft:wither_skull %.2f %.2f %.2f {Motion:[0.5d,0d,0d],acceleration_power:0.1d,Owner:[I;%d,%d,%d,%d]}`, ex-1.5, ey+1.2, ez, owner[0], owner[1], owner[2], owner[3]))
		c.Settle()

		servertest.UntilTicks(t, srv, 40, "wither skull hits the enderman", func() bool {
			for _, it := range srv.ThrownInDimension("minecraft:overworld") {
				if it.Kind == "minecraft:wither_skull" {
					return false
				}
			}
			return true
		})

		mx, my, mz, ok := srv.MobPos(id)
		if !ok {
			t.Fatal("enderman disappeared")
		}
		if mx == ex && my == ey && mz == ez {
			t.Error("enderman did not teleport away from wither skull")
		}
		if hp, _ := srv.MobHealth(id); hp != 40 {
			t.Errorf("enderman health = %v, want 40", hp)
		}
		if dur, amp, has := srv.MobEffectOf(id, "minecraft:wither"); has {
			t.Errorf("enderman received wither effect (duration=%d, amp=%d) after dodging wither skull", dur, amp)
		}
	})

	t.Run("shulker_bullet", func(t *testing.T) {
		t.Parallel()
		srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
		srv.SetSpawning(false)
		servertest.HoldTicks(t, srv)

		at := srv.PlayerPosition("Watcher")
		ex, ey, ez := math.Floor(at.X)+6.5, at.Y, math.Floor(at.Z)+0.5
		id := srv.SpawnMobSeeded("minecraft:enderman", ex, ey, ez, 4)
		srv.SetMobNoAI(id)
		servertest.RunTicks(t, srv, 1)

		c.ChatCommand(fmt.Sprintf(`summon minecraft:shulker_bullet %.2f %.2f %.2f {Motion:[0.5d,0d,0d],NoGravity:1b}`, ex-1.5, ey+1.2, ez))
		c.Settle()

		servertest.UntilTicks(t, srv, 40, "shulker bullet hits the enderman", func() bool {
			for _, it := range srv.ThrownInDimension("minecraft:overworld") {
				if it.Kind == "minecraft:shulker_bullet" {
					return false
				}
			}
			return true
		})

		mx, my, mz, ok := srv.MobPos(id)
		if !ok {
			t.Fatal("enderman disappeared")
		}
		if mx == ex && my == ey && mz == ez {
			t.Error("enderman did not teleport away from shulker bullet")
		}
		if hp, _ := srv.MobHealth(id); hp != 40 {
			t.Errorf("enderman health = %v, want 40", hp)
		}
		if dur, amp, has := srv.MobEffectOf(id, "minecraft:levitation"); has {
			t.Errorf("enderman received levitation effect (duration=%d, amp=%d) after dodging shulker bullet", dur, amp)
		}
	})

	t.Run("llama_spit", func(t *testing.T) {
		t.Parallel()
		srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
		srv.SetSpawning(false)
		servertest.HoldTicks(t, srv)

		at := srv.PlayerPosition("Watcher")
		ex, ey, ez := math.Floor(at.X)+6.5, at.Y, math.Floor(at.Z)+0.5
		id := srv.SpawnMobSeeded("minecraft:enderman", ex, ey, ez, 5)
		srv.SetMobNoAI(id)
		llamaID := srv.SpawnMobSeeded("minecraft:llama", ex-5, ey, ez, 6)
		srv.SetMobNoAI(llamaID)
		llamaUUID, ok := srv.MobUUID(llamaID)
		if !ok {
			t.Fatal("llama UUID not found")
		}
		owner := nbt.UUIDToIntArray(uuid.MustParse(llamaUUID))
		servertest.RunTicks(t, srv, 1)

		c.ChatCommand(fmt.Sprintf(`summon minecraft:llama_spit %.2f %.2f %.2f {Motion:[0.5d,0d,0d],NoGravity:1b,Owner:[I;%d,%d,%d,%d]}`, ex-1.5, ey+1.2, ez, owner[0], owner[1], owner[2], owner[3]))
		c.Settle()

		// LlamaSpit.onHitEntity does not discard the spit on hit; wait for the
		// hit to land (or a few ticks of flight past the enderman).
		servertest.RunTicks(t, srv, 10)

		mx, my, mz, ok := srv.MobPos(id)
		if !ok {
			t.Fatal("enderman disappeared")
		}
		if hp, _ := srv.MobHealth(id); hp >= 40 {
			t.Errorf("enderman health = %v after llama spit, want < 40", hp)
		}
		if dist := math.Hypot(mx-ex, mz-ez); dist > 2 || math.Abs(my-ey) > 2 {
			t.Errorf("enderman moved from (%.2f,%.2f,%.2f) to (%.2f,%.2f,%.2f), want no dodge teleport", ex, ey, ez, mx, my, mz)
		}
	})
}
