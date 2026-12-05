package combat

import (
	"bytes"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func packetEntityID(data []byte) (int32, bool) {
	id, _, err := protocol.ReadVarInt(bytes.NewReader(data))
	return id, err == nil
}

func cowShoved(data []byte) bool {
	r := protocol.NewReader(data)
	r.ReadVarInt()
	_, vy, _ := r.ReadLpVec3()
	return vy > 0
}

func TestAnInvulnerableMobIgnoresASurvivalSwing(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.CombatTestConfig(), "Bruiser", servertest.OpsListing(t, "Bruiser"))
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()

	c.ChatCommand(`summon minecraft:cow 5.5 64 5.5 {Invulnerable:1b}`)
	mob := c.ExpectMobSpawn(protocol.EntityTypeCow)

	srv.GiveSlot("Bruiser", player.HotbarSlot, protocol.ItemStack{
		ItemID: servertest.MustItemID(t, "minecraft:diamond_sword"), Count: 1,
	})
	servertest.AwaitFullSwing(t, srv, "Bruiser")
	servertest.HoldTicks(t, srv)
	c.Attack(mob.EntityID)
	c.ExpectNoneWithinTicks(srv, 10, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayDamageEvent, protocol.IDPlayHurtAnimation,
			protocol.IDPlayEntityEvent:
			return true
		case protocol.IDPlaySetEntityMotion:
			return cowShoved(data)
		}
		return false
	})
	if got, ok := srv.MobHealth(mob.EntityID); !ok || got != 10 {
		c.T.Errorf("the invulnerable cow's health = %v, %v; want its full 10", got, ok)
	}
}

func TestAnInvulnerableMobTurnsAsideArrowsAndBlasts(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.CombatTestConfig(), "Sniper", servertest.OpsListing(t, "Sniper"))
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()

	c.ChatCommand(`summon minecraft:cow 5.5 64 5.5 {Invulnerable:1b}`)
	mob := c.ExpectMobSpawn(protocol.EntityTypeCow)

	servertest.HoldTicks(t, srv)
	if id := srv.ShootPlayerArrow("Sniper", 2.5, 64.5, 5.5, 10, 0, 0); id == 0 {
		t.Fatal("the arrow never flew")
	}
	c.ExpectNoneWithinTicks(srv, 10, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayDamageEvent, protocol.IDPlayHurtAnimation,
			protocol.IDPlaySetEntityMotion:
			if eid, ok := packetEntityID(data); ok && eid != mob.EntityID {
				return false
			}
			return id != protocol.IDPlaySetEntityMotion || cowShoved(data)
		}
		return false
	})
	if got, ok := srv.MobHealth(mob.EntityID); !ok || got != 10 {
		c.T.Errorf("the invulnerable cow's health after the arrow = %v, %v; want its full 10", got, ok)
	}

	srv.StopTick()
	beforeX, beforeY, beforeZ, ok := srv.MobVelocity(mob.EntityID)
	if !ok {
		t.Fatal("the invulnerable cow is not in the herd")
	}
	srv.BlastAt(5.5, 64, 5.5, 2)
	if got, ok := srv.MobHealth(mob.EntityID); !ok || got != 10 {
		c.T.Errorf("the invulnerable cow's health after the blast = %v, %v; want its full 10", got, ok)
	}
	vx, vy, vz, ok := srv.MobVelocity(mob.EntityID)
	if !ok {
		t.Fatal("the invulnerable cow is not in the herd")
	}
	if dx, dy, dz := vx-beforeX, vy-beforeY, vz-beforeZ; dx*dx+dy*dy+dz*dz == 0 {
		c.T.Errorf("the blast left the invulnerable cow unpushed: velocity = (%v, %v, %v) from (%v, %v, %v)",
			vx, vy, vz, beforeX, beforeY, beforeZ)
	}
}

func TestACreativeSwingStillHurtsAnInvulnerableMob(t *testing.T) {
	t.Parallel()
	srv, c, attacker := servertest.JoinAs(t, servertest.BlockTestConfig(), "Creator", servertest.OpsListing(t, "Creator"))
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()

	c.ChatCommand(`summon minecraft:cow 5.5 64 5.5 {Invulnerable:1b}`)
	mob := c.ExpectMobSpawn(protocol.EntityTypeCow)

	servertest.AwaitFullSwing(t, srv, "Creator")
	if got := c.Strike(mob.EntityID, attacker); got >= 10 {
		c.T.Errorf("a creative blow left the invulnerable cow at %v, want it hurt", got)
	}
}

func TestKillStillKillsAnInvulnerableMob(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.CombatTestConfig(), "Reaper", servertest.OpsListing(t, "Reaper"))
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()

	c.ChatCommand(`summon minecraft:cow 5.5 64 5.5 {Invulnerable:1b}`)
	c.ExpectMobSpawn(protocol.EntityTypeCow)

	c.ChatCommand("kill @e[type=minecraft:cow]")
	servertest.PollUntil(t, 10*time.Second, func() bool { return srv.MobCount() == 0 })
}

func TestAnInvulnerableMobKeepsItsFlagThroughAReload(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.LevelName = t.TempDir()
	srv, c := servertest.Join(t, cfg, "Keeper", servertest.OpsListing(t, "Keeper"))

	c.ChatCommand(`summon minecraft:cow 1.5 64 0.5 {Invulnerable:1b}`)
	c.ExpectMobSpawn(protocol.EntityTypeCow)

	srv.FlushMobs()
	c.Disconnect()
	srv.Shutdown()

	restarted := *cfg
	againSrv, reconnect := servertest.Start(t, &restarted)
	again := reconnect()
	again.Login("Keeper")
	again.Configure()
	back, ok := again.EnterWorldSeeingMob("Keeper", protocol.EntityTypeCow)
	if !ok {
		t.Fatal("the restarted server woke no cow")
	}
	again.MarkLoaded()
	againSrv.SetMobNoAI(back.EntityID)

	again.MoveToGround(1.5, 64, 2.5, true)
	again.Settle()
	servertest.AwaitFullSwing(t, againSrv, "Keeper")
	servertest.HoldTicks(t, againSrv)
	again.Attack(back.EntityID)
	again.ExpectNoneWithinTicks(againSrv, 10, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayDamageEvent, protocol.IDPlayHurtAnimation,
			protocol.IDPlayEntityEvent, protocol.IDPlaySetEntityMotion:
			eid, ok := packetEntityID(data)
			return ok && eid == back.EntityID
		}
		return false
	})
	if got, ok := againSrv.MobHealth(back.EntityID); !ok || got != 10 {
		again.T.Errorf("the reloaded cow's health = %v, %v; want its full 10", got, ok)
	}
}
