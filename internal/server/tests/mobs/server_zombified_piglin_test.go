package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

const piglin = "minecraft:zombified_piglin"

func piglinWorld(t *testing.T) (*servertest.Client, int32, *server.Server) {
	t.Helper()
	srv, connect := servertest.Start(t, servertest.HostileTestConfig(), servertest.OpsListing(t, "Slayer"))
	srv.SetDayTime(18000)
	c := connect()
	id := c.JoinAs("Slayer")
	c.MoveToGround(2.5, 64, 0.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)
	return c, id, srv
}

func TestAZombifiedPiglinIgnoresAPlayerBesideIt(t *testing.T) {
	t.Parallel()
	_, playerID, srv := piglinWorld(t)
	a := srv.SpawnMob(piglin, 5.5, 64, 0.5)
	b := srv.SpawnMob(piglin, 5.5, 64, 3.5)
	for range 20 {
		servertest.RunTicks(t, srv, 10)
		for _, id := range []int32{a, b} {
			if got := srv.MobTargetID(id); got != 0 {
				t.Fatalf("piglin %d targets %d, want nobody (player %d)", id, got, playerID)
			}
			if got := srv.MobAngerTicks(id); got != 0 {
				t.Fatalf("piglin %d has %d ticks of anger, want none", id, got)
			}
		}
	}
}

func hitPiglin(t *testing.T, c *servertest.Client, srv *server.Server) int32 {
	t.Helper()
	a := srv.SpawnMob(piglin, 3.5, 64, 0.5)
	servertest.AwaitFullSwing(t, srv, "Slayer")
	c.Attack(a)
	c.Settle()
	return a
}

func TestStrikingAZombifiedPiglinAngersItAndAlertsTheOthers(t *testing.T) {
	t.Parallel()
	c, playerID, srv := piglinWorld(t)
	c.ChatCommand("effect give @s minecraft:resistance 100 4")
	c.Settle()
	a := hitPiglin(t, c, srv)
	servertest.UntilTicks(t, srv, 5, "the struck piglin's target", func() bool { return srv.MobTargetID(a) == playerID })
	servertest.RunTicks(t, srv, 1)
	if got := srv.MobAngerTicks(a); got < 400 || got > 780 {
		t.Errorf("anger after the blow = %d ticks, want 400 to 780", got)
	}
	late := srv.SpawnMob(piglin, 22.5, 64, 0.5)
	servertest.UntilTicks(t, srv, 130, "the late piglin's target", func() bool { return srv.MobTargetID(late) == playerID })
	if srv.MobAngerTicks(late) == 0 {
		t.Error("the alerted piglin has no anger")
	}
}

func TestAZombifiedPiglinCalmsDownAfterTheVanillaTime(t *testing.T) {
	t.Parallel()
	c, playerID, srv := piglinWorld(t)
	a := hitPiglin(t, c, srv)
	servertest.UntilTicks(t, srv, 5, "the target", func() bool { return srv.MobTargetID(a) == playerID })
	hit := srv.TicksRun()
	servertest.RunTicks(t, srv, 1)
	c.ChatCommand("tp Slayer 2.5 64 60.5")
	c.Settle()
	servertest.UntilTicks(t, srv, 20, "the teleport", func() bool { return srv.PlayerPosition("Slayer").Z == 60.5 })
	servertest.UntilTicks(t, srv, 900, "the anger ends", func() bool { return srv.MobAngerTicks(a) == 0 })
	if got := srv.MobTargetID(a); got != 0 {
		t.Errorf("target after the anger = %d, want none", got)
	}
	if elapsed := srv.TicksRun() - hit; elapsed < 395 || elapsed > 830 {
		t.Errorf("anger lasted %d ticks after the blow, want 20 to 39 seconds", elapsed)
	}
}

func TestAZombifiedPiglinTakesNoFireDamage(t *testing.T) {
	t.Parallel()
	_, _, srv := piglinWorld(t)
	id := srv.SpawnMob(piglin, 5.5, 64, 0.5)
	srv.SetMobFire(id, 1000)
	servertest.RunTicks(t, srv, 60)
	if h, ok := srv.MobHealth(id); !ok || h != 20 {
		t.Errorf("health after 60 ticks aflame = %v (%v), want 20", h, ok)
	}
}
