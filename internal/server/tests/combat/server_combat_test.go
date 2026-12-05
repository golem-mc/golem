package combat

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func combatTestConfig() *config.Config {
	cfg := config.Default()
	cfg.OnlineMode = false
	return cfg
}

func swordDamage() float64 {
	sword, ok := registry.ItemID("minecraft:diamond_sword")
	if !ok {
		panic("the item registry has no diamond sword")
	}
	return 1.0 + float64(registry.AttackDamage(sword))
}

func TestARightClickNeverStrikes(t *testing.T) {
	t.Parallel()
	srv, c, attacker := servertest.JoinAs(t, combatTestConfig(), "Clicker")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()

	servertest.HoldTicks(t, srv)
	mobID := srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
	for _, hand := range []int32{protocol.HandMain, protocol.HandOff} {
		c.Send(protocol.IDPlayInteractIn, func(b *protocol.Buffer) {
			b.PutVarInt(mobID)
			b.PutVarInt(hand)
			b.PutLpVec3(0.2, 1.1, -0.1)
			b.PutBool(false)
		})
	}
	c.Settle()

	c.ReadTicks(srv, 10, func(gotID int32, data []byte) bool {
		switch gotID {
		case protocol.IDPlayDamageEvent, protocol.IDPlayHurtAnimation,
			protocol.IDPlayEntityEvent:
			c.T.Fatalf("a right-click was answered with packet 0x%02X (% X)", gotID, data)
		case protocol.IDPlaySetEntityMotion:
			r := protocol.NewReader(data)
			r.ReadVarInt()
			if _, vy, _ := r.ReadLpVec3(); vy > 0 {
				c.T.Fatalf("a right-click shoved the cow (% X)", data)
			}
		}
		return false
	})

	srv.GiveSlot("Clicker", player.HotbarSlot, protocol.ItemStack{
		ItemID: servertest.MustItemID(t, "minecraft:diamond_sword"), Count: 1,
	})
	awaitFullSwing(t, srv, "Clicker")
	if got := c.Strike(mobID, attacker); math.Abs(float64(got)-(10-swordDamage())) > 0.01 {
		c.T.Errorf("the cow's health after the clicks and one whole blow = %v, want %v",
			got, 10-swordDamage())
	}
}

func TestASwingRecoversBeforeItsNextBlow(t *testing.T) {
	t.Parallel()
	srv, c, attacker := servertest.JoinAs(t, combatTestConfig(), "Duelist")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()

	srv.StopTick()
	srv.GiveSlot("Duelist", player.HotbarSlot, protocol.ItemStack{
		ItemID: servertest.MustItemID(t, "minecraft:diamond_sword"), Count: 1,
	})
	srv.TickSurvival()
	full := swordDamage()

	afterFirst := c.StrikeFresh(srv, 5.5, 5.5, attacker)
	if got, floor := afterFirst, float32(10-full*0.5); got < floor {
		c.T.Errorf("health after the hurried swing = %v, want at least %v (the blow's %v of the whole %v)",
			got, floor, 10-got, full)
	}
	if afterFirst >= 10 {
		c.T.Errorf("the hurried swing landed nothing at all: health %v", afterFirst)
	}

	awaitRecovery(t, srv)
	afterSecond := c.StrikeFresh(srv, 6.5, 4.5, attacker)
	if got, want := afterSecond, float32(10-full); math.Abs(float64(got-want)) > 0.01 {
		c.T.Errorf("health after the recovered swing = %v, want %v (the whole %v off a full ten)", got, want, full)
	}

	awaitRecovery(t, srv)
	srv.StopTick()
	c.Swing()
	afterThird := c.StrikeFresh(srv, 7.5, 5.5, attacker)
	if got, floor := afterThird, float32(10-full*0.5); got < floor {
		c.T.Errorf("health after the swing's blow = %v, want at least %v (the blow held under half)", got, floor)
	}

	iron := servertest.MustItemID(t, "minecraft:iron_sword")
	ironFull := 1.0 + float64(registry.AttackDamage(iron))
	srv.GiveSlot("Duelist", player.HotbarSlot, protocol.ItemStack{ItemID: iron, Count: 1})
	srv.TickSurvival()
	afterFourth := c.StrikeFresh(srv, 8.5, 4.5, attacker)
	if got, floor := afterFourth, float32(10-ironFull*0.5); got < floor {
		c.T.Errorf("health after the swapped blade's hurried blow = %v, want at least %v", got, floor)
	}

	awaitRecovery(t, srv)
	afterFifth := c.StrikeFresh(srv, 8.0, 5.5, attacker)
	if got, want := afterFifth, float32(10-ironFull); math.Abs(float64(got-want)) > 0.01 {
		c.T.Errorf("health after the recovered iron blow = %v, want %v", got, want)
	}
}

func awaitRecovery(t *testing.T, srv *server.Server) {
	t.Helper()
	srv.StartTick()
	servertest.UntilTicks(t, srv, 200, "condition", func() bool { return srv.AttackTicks("Duelist") >= 15 })
}

func TestAMobIsShovedOffAPlayer(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, combatTestConfig(), "Crowd")
	c.MoveToGround(20.5, 64, 20.5, true)
	c.Settle()

	const spawnX, spawnZ = 20.6, 20.5
	mobID := srv.SpawnMob("minecraft:cow", spawnX, 64, spawnZ)
	c.ExpectMobSpawn(protocol.EntityTypeCow)

	moved := 0.0
	servertest.WaitForTicks(t, srv, 60, func() bool {
		x, _, z, ok := srv.MobPos(mobID)
		if ok {
			moved = math.Hypot(x-spawnX, z-spawnZ)
		}
		return !ok || moved >= 0.3
	})
	if moved < 0.3 {
		c.T.Errorf("the cow overlapped by the player drifted %v in sixty ticks, want at least 0.3 of the shove", moved)
	}
}

const swingRecovered = 13

func awaitFullSwing(t *testing.T, srv *server.Server, name string) {
	t.Helper()
	since := srv.TicksRun()
	servertest.UntilTicks(t, srv, 200, "condition", func() bool {
		return srv.TicksRun() >= since+2 && srv.AttackTicks(name) >= swingRecovered
	})
}

func TestAnAttackBeyondReachStrikesNothing(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, combatTestConfig())

	striker := connect()
	striker.JoinAs("Striker")
	striker.MoveToGround(2.5, 64, 5.5, true)
	striker.Settle()

	target := connect()
	target.JoinAs("Target")
	targetID := striker.ExpectPlayerAdded("Target")

	target.MoveToGround(8.81, 64, 5.5, true)
	target.Settle()
	servertest.HoldTicks(t, srv)
	striker.Attack(targetID)
	striker.ReadTicks(srv, 10, func(gotID int32, data []byte) bool {
		switch gotID {
		case protocol.IDPlayDamageEvent, protocol.IDPlayHurtAnimation:
			striker.T.Fatalf("a swing past the reach was answered with packet 0x%02X (% X)", gotID, data)
		}
		return false
	})

	target.MoveToGround(8.8, 64, 5.5, true)
	target.Settle()
	striker.Attack(targetID)
	r := protocol.NewReader(striker.ExpectPlay(protocol.IDPlayDamageEvent))
	if got := r.ReadVarInt(); got != targetID {
		striker.T.Errorf("the in-reach blow landed on entity %d, want %d", got, targetID)
	}
}
