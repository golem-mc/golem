package mobs

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"math"
	"testing"
)

type reinforcedZombie struct {
	id      int32
	x, y, z float64
	target  int32
	struck  bool
}

func reinforcementRun(t *testing.T, difficulty uint8, ticks uint64, rules ...string) (zombies []reinforcedZombie, playerID int32) {
	t.Helper()
	cfg := servertest.HostileTestConfig()
	srv, connect := servertest.Start(t, cfg)
	srv.SetSpawning(false)
	for _, rule := range rules {
		srv.SetGameRule(rule, false)
	}
	srv.SetDayTime(18000) // midnight: dark enough for the called zombie to stand
	srv.SetDifficulty(difficulty)
	c := connect()
	playerID = c.JoinAs("Attacker")

	servertest.HoldTicks(t, srv)
	struck := srv.SpawnMob("minecraft:zombie", 3.5, 64, 0.5)
	srv.SetMobReinforcementBase(struck, 1)
	swing := func() {
		servertest.UntilTicks(t, srv, 40, "the swing recovers", func() bool { return srv.AttackTicks("Attacker") >= servertest.SwingRecovered })
	}
	swing()
	c.MoveToGround(2.5, 64, 0.5, true)
	c.Attack(struck)
	c.Settle()

	for ran := uint64(0); ran < ticks && srv.MobCount() < 2; ran++ {
		servertest.RunTicks(t, srv, 1)
		if ran%20 == 19 && srv.MobCount() < 2 {
			swing()
			c.Attack(struck)
			c.Settle()
		}
	}
	for _, m := range srv.Mobs() {
		if m.Kind != "minecraft:zombie" {
			continue
		}
		zombies = append(zombies, reinforcedZombie{m.ID, m.X, m.Y, m.Z, srv.MobTargetID(m.ID), m.ID == struck})
	}
	return zombies, playerID
}

func TestAHurtZombieOnHardCallsAReinforcement(t *testing.T) {
	t.Parallel()
	zombies, playerID := reinforcementRun(t, 3, 100)
	if len(zombies) != 2 {
		t.Fatalf("%d zombies stood after the struck one's call, want 2", len(zombies))
	}
	struck, called := zombies[0], zombies[1]
	if !struck.struck {
		struck, called = called, struck
	}
	if called.target != playerID {
		t.Errorf("the called zombie hunts %d, want the player %d", called.target, playerID)
	}
	far := math.Max(math.Abs(math.Floor(called.x)-math.Floor(struck.x)),
		math.Max(math.Abs(math.Floor(called.y)-math.Floor(struck.y)), math.Abs(math.Floor(called.z)-math.Floor(struck.z))))
	if far < 7 {
		t.Errorf("the called zombie stands %.0f blocks from the caller's block on its farthest axis, want 7 or more", far)
	}
}

func TestAHurtZombieBelowHardCallsNoReinforcement(t *testing.T) {
	t.Parallel()
	for _, difficulty := range []uint8{1, 2} {
		zombies, _ := reinforcementRun(t, difficulty, 100)
		if len(zombies) != 1 {
			t.Errorf("difficulty %d: %d zombies stood after a hurt, want the struck one alone", difficulty, len(zombies))
		}
	}
}
