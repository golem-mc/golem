package combat

import (
	"math"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
)

func TestPvpOffTurnsAPlayersPunchAndSweepAside(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.PvpOffServer(t)

	fencer := connect()
	fencer.JoinAs("Fencer")
	fencer.MoveToGround(2.5, 64, 5.5, true)
	fencer.MoveToGround(2.5, 64, 5.5, true)

	victim := connect()
	victimID := victim.JoinAs("Victim")
	victim.MoveToGround(4.5, 64, 5.5, true)
	victim.MoveToGround(4.5, 64, 5.5, true)
	fencer.Settle()
	victim.Settle()

	fencer.Attack(victimID)
	if h := fencer.HearBlow(victimID); !slices.Equal(h.Sounds, []string{"nodamage"}) {
		t.Errorf("attack sounds of the refused punch = %v, want nodamage alone", h.Sounds)
	}
	if got := srv.PlayerHealth("Victim"); math.Abs(got-20) > 0.01 {
		t.Errorf("health after the refused punch = %v of twenty, want no hurt", got)
	}

	srv.GiveSlot("Fencer", player.HotbarSlot, protocol.ItemStack{
		ItemID: servertest.MustItemID(t, "minecraft:iron_sword"), Count: 1,
	})
	servertest.AwaitFullSwing(t, srv, "Fencer")
	srv.StopTick()
	victim.MoveToGround(4.5, 64, 4.5, true)
	victim.Settle()
	stricken := srv.SpawnMob("minecraft:cow", 4.5, 64, 5.5)
	beside := srv.SpawnMob("minecraft:cow", 5.45, 64, 5.5)
	fencer.Settle()
	victim.Settle()

	fencer.Attack(stricken)
	fencer.Settle()
	heard := victim.HearBodies()
	if got := heard.Healths[beside]; math.Abs(float64(got)-9) > 0.01 {
		t.Errorf("the mob swept beside the victim was left at %v, want the sweep's one off a ten", got)
	}
	if got := srv.PlayerHealth("Victim"); math.Abs(got-20) > 0.01 {
		t.Errorf("health after the sweep = %v of twenty, want no hurt", got)
	}
}

func TestPvpOffAPlayersArrowPassesThroughAPlayer(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.PvpOffServer(t)

	shooter := connect()
	shooter.JoinAs("Shooter")
	shooter.MoveToGround(5.5, 64, 0.5, true)

	victim := connect()
	victimID := victim.JoinAs("Victim")
	victim.MoveToGround(0.5, 64, 0.5, true)
	shooter.Settle()
	victim.Settle()

	arrowID := srv.ShootPlayerArrow("Shooter", 4.5, 65, 0.5, -2, 0, 0)
	srv.IgniteArrow(arrowID, 100)
	shot := &deflectionWatch{c: shooter, arrowID: arrowID, bodyID: victimID}
	struck := &deflectionWatch{c: victim, arrowID: arrowID, bodyID: victimID}
	watchDeflection(t, srv, servertest.SkeletonTicks, func() bool {
		return shot.landed && struck.landed
	}, shot, struck)

	if shot.bounced || struck.bounced {
		t.Error("the player's arrow was deflected off the victim under pvp off")
	}
	if !shot.landed || !struck.landed {
		t.Fatal("the player's arrow never flew through the victim to land beyond them")
	}
	if shot.hurt || struck.hurt {
		t.Error("the player's arrow drew blood under pvp off")
	}
	if got := srv.PlayerHealth("Victim"); math.Abs(got-20) > 0.01 {
		t.Errorf("victim health after the arrow = %v of twenty, want no hurt", got)
	}
	if got := srv.PlayerFire("Victim"); got > 0 {
		t.Errorf("victim fire after the burning arrow = %d ticks, want no burn", got)
	}
	if !srv.ArrowAlive(arrowID) {
		t.Error("the arrow flown through the victim is not in the world any more")
	}
}

func TestPvpOffStillTakesMobFallAndFire(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.CombatTestConfig(), "Victim", func(s *server.Server) {
		s.SetGameRule("pvp", false)
	})
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()

	if !srv.Hurt("Victim", 1) {
		t.Error("a mob's blow was refused under pvp off")
	}
	if got := srv.PlayerHealth("Victim"); math.Abs(got-19) > 0.01 {
		t.Errorf("health after the mob's blow = %v, want 19", got)
	}
	srv.SetHealth("Victim", 20)

	srv.StopTick()
	c.MoveToGround(0.5, 70, 0.5, false)
	c.MoveToGround(0.5, 67, 0.5, false)
	c.MoveToGround(0.5, 64, 0.5, true)
	servertest.PollUntil(t, servertest.ExpectTimeout, func() bool { return srv.PlayerHealth("Victim") < 20 })
	if got := srv.PlayerHealth("Victim"); math.Abs(got-17) > 0.01 {
		t.Errorf("health after the fall = %v, want 17", got)
	}
	srv.SetHealth("Victim", 20)

	srv.SetPlayerFire("Victim", 20)
	srv.TickSurvival()
	if got := srv.PlayerHealth("Victim"); got >= 20 {
		t.Errorf("health after the fire = %v, want under 20", got)
	}
}
