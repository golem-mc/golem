package mobs

import (
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: HappyGhast.checkRestriction
func TestHappyGhastUpdatesItsHome(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = 3, 3
	srv, _ := servertest.Join(t, cfg, "Watcher", func(s *server.Server) {
		servertest.FreezeUntilHeld(t, s)
	})
	servertest.HoldTicks(t, srv)
	const ghast = "@e[type=happy_ghast,limit=1]"
	checkHome := func(ticks int, radius, pos string) {
		t.Helper()
		servertest.RunTicks(t, srv, ticks)
		if got := savedField(t, srv, "happy_ghast", "home_radius"); got != radius {
			t.Errorf("home_radius = %s, want %s", got, radius)
		}
		if got := savedField(t, srv, "happy_ghast", "home_pos"); got != pos {
			t.Errorf("home_pos = %s, want %s", got, pos)
		}
	}
	srv.RunLine("summon happy_ghast -47.5 70.5 0.5")
	checkHome(2, "64", "[I; -48, 70, 0]")

	srv.RunLine("item replace entity " + ghast + " armor.body with white_harness")
	checkHome(2, "32", "[I; -48, 70, 0]")
	srv.RunLine("tp " + ghast + " 52.5 70.5 0.5")
	checkHome(2, "32", "[I; 52, 70, 0]")
	srv.RunLine("tp " + ghast + " 5.5 70.5 0.5")
	checkHome(1, "32", "[I; 52, 70, 0]")
	srv.RunLine("tp " + ghast + " 4.5 70.5 0.5")
	checkHome(1, "32", "[I; 4, 70, 0]")
}

// vanilla: HappyGhast.checkRestriction, PathfinderMob.whenLeashedTo
func TestGhastlingUsesTheLeashHomeWhileLeashed(t *testing.T) {
	t.Parallel()
	const watcher = "Watcher"
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, watcher, func(s *server.Server) {
		servertest.FreezeUntilHeld(t, s)
	})
	servertest.HoldTicks(t, srv)
	srv.RunLine("summon happy_ghast 3.5 64.5 0.5 {Age:-24000}")
	ghast := c.ExpectMobSpawn(protocol.EntityTypeHappyGhast)
	servertest.RunTicks(t, srv, 1)
	if got := savedField(t, srv, "happy_ghast", "home_radius"); got != "32" {
		t.Fatalf("ghastling's free home radius = %s, want 32", got)
	}

	giveLead(t, srv, watcher, 1)
	c.UseOn(ghast.EntityID)
	if _, holder := c.ExpectLinkPacket(); holder != c.PlayerEntityID {
		t.Fatalf("leash holder = %d, want %d", holder, c.PlayerEntityID)
	}
	servertest.RunTicks(t, srv, 1)
	if got := savedField(t, srv, "happy_ghast", "home_radius"); got != "9" {
		t.Errorf("ghastling's leashed home radius = %s, want 9", got)
	}
}

// vanilla: HappyGhast.checkRestriction, HappyGhast.removePassenger
func TestHappyGhastClearsHomeWhenItsLastRiderLeaves(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, _ := servertest.Join(t, cfg, "Rider", func(s *server.Server) {
		servertest.FreezeUntilHeld(t, s)
	})
	servertest.HoldTicks(t, srv)
	const ghast = "@e[type=happy_ghast,limit=1]"
	const pig = "@e[type=pig,limit=1]"
	checkRadius := func(want string) {
		t.Helper()
		if got := savedField(t, srv, "happy_ghast", "home_radius"); got != want {
			t.Fatalf("home_radius = %s, want %s", got, want)
		}
	}
	checkCleared := func() {
		t.Helper()
		if got := savedField(t, srv, "happy_ghast", "{}"); strings.Contains(got, "home_pos") || strings.Contains(got, "home_radius") {
			t.Fatalf("home survived the last dismount: %s", got)
		}
	}

	srv.RunLine("summon happy_ghast 4.5 64.5 0.5")
	srv.RunLine("summon pig 4.5 64 4.5 {NoAI:1b}")
	servertest.RunTicks(t, srv, 1)
	checkRadius("64")

	srv.RunLine("item replace entity " + ghast + " armor.body with white_harness")
	srv.RunLine("ride " + pig + " mount " + ghast)
	servertest.RunTicks(t, srv, 1)
	checkRadius("64")

	srv.RunLine("ride Rider mount " + ghast)
	srv.RunLine("ride " + pig + " dismount")
	checkRadius("64")
	srv.RunLine("ride Rider dismount")
	checkCleared()

	servertest.RunTicks(t, srv, 1)
	checkRadius("32")
	srv.RunLine("ride " + pig + " mount " + ghast)
	srv.RunLine("ride " + pig + " dismount")
	checkCleared()

	servertest.RunTicks(t, srv, 1)
	checkRadius("32")
	pos := savedField(t, srv, "happy_ghast", "home_pos")
	const display = "@e[type=text_display,limit=1]"
	srv.RunLine(`summon text_display 4.5 64 4.5 {text:"Rider"}`)
	srv.RunLine("ride " + display + " mount " + ghast)
	srv.RunLine("ride " + pig + " mount " + ghast)
	srv.RunLine("ride " + pig + " dismount")
	checkRadius("32")
	srv.RunLine("ride Rider mount " + ghast)
	srv.RunLine("ride Rider dismount")
	checkRadius("32")

	srv.RunLine("item replace entity " + ghast + " armor.body with air")
	servertest.RunTicks(t, srv, 1)
	checkRadius("32")
	if got := savedField(t, srv, "happy_ghast", "home_pos"); got != pos {
		t.Errorf("home_pos with a fixture aboard = %s, want %s", got, pos)
	}
	srv.RunLine("ride " + display + " dismount")
	checkCleared()

	srv.RunLine("data merge entity " + ghast + " {home_pos:" + pos + ",home_radius:64}")
	checkRadius("64")
	srv.RunLine("ride " + display + " mount " + ghast)
	srv.RunLine("kill " + display)
	checkCleared()

	servertest.RunTicks(t, srv, 1)
	checkRadius("64")
	const stand = "@e[type=armor_stand,limit=1]"
	const mannequin = "@e[type=mannequin,limit=1]"
	srv.RunLine("summon armor_stand 4.5 64 4.5")
	srv.RunLine("summon mannequin 4.5 64 4.5")
	srv.RunLine("ride " + stand + " mount " + ghast)
	srv.RunLine("ride " + pig + " mount " + ghast)
	srv.RunLine("ride " + pig + " dismount")
	checkRadius("64")
	srv.RunLine("ride " + mannequin + " mount " + ghast)
	srv.RunLine("ride " + stand + " dismount")
	checkRadius("64")
	srv.RunLine("kill " + mannequin)
	checkCleared()
}
