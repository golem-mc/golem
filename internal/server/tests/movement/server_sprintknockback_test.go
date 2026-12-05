package movement

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
)

func TestAStandingHitShovesTheHurtsOwnKnockback(t *testing.T) {
	t.Parallel()
	srv, c, attacker := servertest.JoinAs(t, servertest.CombatTestConfig(), "Walker", servertest.OpsListing(t, "Walker"))
	c.MoveToGrounded(2.5, 64, 5.5, -90, 0, true)
	c.Settle()

	servertest.AwaitFullSwing(t, srv, "Walker")
	srv.StopTick()
	c.ChatCommand("summon minecraft:zombie 5.5 64 5.5 {NoAI:1b}")
	mob := c.ExpectMobSpawn(protocol.EntityTypeZombie).EntityID
	srv.SetMobKnockbackResistance(mob, 0)
	if got := c.StrikeMobMotion(mob, attacker); math.Abs(got-0.4) > 0.01 {
		t.Errorf("a standing bare-hand blow shoved the zombie at %v, want the hurt's own 0.4", got)
	}
}

func TestASprintingHitAddsTheKnockback(t *testing.T) {
	t.Parallel()
	srv, c, attacker := servertest.JoinAs(t, servertest.CombatTestConfig(), "Runner")
	c.MoveToGrounded(2.5, 64, 5.5, -90, 0, true)
	c.Settle()

	servertest.AwaitFullSwing(t, srv, "Runner")
	srv.StopTick()
	mob := srv.SpawnMob("minecraft:zombie", 5.5, 64, 5.5)
	c.ExpectMobSpawn(protocol.EntityTypeZombie)
	srv.SetMobKnockbackResistance(mob, 0)
	c.SendSprint(attacker, true)
	if got := c.StrikeMobMotion(mob, attacker); math.Abs(got-0.7) > 0.01 {
		t.Errorf("a sprinting bare-hand blow shoved the zombie at %v, want the folded 0.7", got)
	}
}

func nextMetadataOf(c *servertest.Client, id int32) (uint8, bool) {
	c.T.Helper()
	for pid, data := range c.Packets(servertest.ExpectTimeout) {
		if pid != protocol.IDPlayEntityMetadata || protocol.NewReader(data).ReadVarInt() != id {
			continue
		}
		return servertest.ParseMetadata(c.T, protocol.NewReader(data)).Flags, true
	}
	return 0, false
}

func TestAKnockbackHitEndsTheAttackersSprint(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.CombatTestConfig())

	victim := connect()
	victimID := victim.JoinAs("Victim")

	attacker := connect()
	attackerID := attacker.JoinAs("Runner")
	victim.ExpectPlayerAdded("Runner")

	attacker.MoveToGrounded(0.5, 64, 0.5, -90, 0, true)
	victim.MoveToGround(3.5, 64, 0.5, true)
	attacker.Settle()
	victim.Settle()

	servertest.AwaitFullSwing(t, srv, "Runner")
	attacker.SendSprint(attackerID, true)
	if got := attacker.ExpectMetadata(); got.Flags&protocol.EntityFlagSprinting == 0 {
		t.Fatalf("entity flags = %#02x, want the sprinting bit set", got.Flags)
	}
	attacker.Send(protocol.IDPlayAttackIn, func(b *protocol.Buffer) { b.PutVarInt(victimID) })
	if got := victim.NextPlayerMotion(); math.Abs(got-0.7) > 0.01 {
		t.Fatalf("a sprinting blow shoved the victim at %v, want the folded 0.7", got)
	}
	if got, ok := nextMetadataOf(attacker, attackerID); !ok || got&protocol.EntityFlagSprinting != 0 {
		t.Errorf("entity flags = %#02x (sent %v) after the blow, want the sprinting bit clear", got, ok)
	}

	servertest.AwaitFullSwing(t, srv, "Runner")
	attacker.Send(protocol.IDPlayAttackIn, func(b *protocol.Buffer) { b.PutVarInt(victimID) })
	if got := victim.NextPlayerMotion(); math.Abs(got-0.4) > 0.01 {
		t.Errorf("the blow after a sprinting one shoved the victim at %v, want the hurt's own 0.4", got)
	}
}

func TestAKnockbackHitOnAMinecartPushesIt(t *testing.T) {
	t.Parallel()
	srv, c, attacker := servertest.JoinAs(t, servertest.CombatTestConfig(), "Runner")
	c.MoveToGrounded(2.5, 64, 5.5, -90, 0, true)
	c.Settle()

	servertest.AwaitFullSwing(t, srv, "Runner")
	srv.StopTick()
	cart := srv.SpawnMinecart(5.5, 64, 5.5)
	c.SendSprint(attacker, true)
	if got, ok := nextMetadataOf(c, attacker); !ok || got&protocol.EntityFlagSprinting == 0 {
		t.Fatalf("entity flags = %#02x (sent %v), want the sprinting bit set", got, ok)
	}
	c.Attack(cart)
	if got, ok := nextMetadataOf(c, attacker); !ok || got&protocol.EntityFlagSprinting != 0 {
		t.Fatalf("entity flags = %#02x (sent %v) after the blow, want the sprinting bit clear", got, ok)
	}
	srv.TickMinecarts(3)
	x, _, z, _, ok := srv.MinecartState(cart)
	if !ok {
		t.Fatal("the cart broke under one blow")
	}
	if x <= 5.6 || math.Abs(z-5.5) > 1e-6 {
		t.Errorf("cart at x=%v z=%v three ticks after the blow, want pushed east of 5.5 along z=5.5", x, z)
	}
}
