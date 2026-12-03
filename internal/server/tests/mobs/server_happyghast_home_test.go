package mobs

import (
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: HappyGhast.checkRestriction
func TestHappyGhastUpdatesItsHome(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.MobTestConfig(), "Watcher", func(s *server.Server) {
		servertest.FreezeUntilHeld(t, s)
	})
	servertest.HoldTicks(t, srv)
	const ghast = "@e[type=happy_ghast,limit=1]"
	checkHome := func(radius, pos string) {
		t.Helper()
		servertest.RunTicks(t, srv, 2)
		if got := savedField(t, srv, "happy_ghast", "home_radius"); got != radius {
			t.Errorf("home_radius = %s, want %s", got, radius)
		}
		if got := savedField(t, srv, "happy_ghast", "home_pos"); got != pos {
			t.Errorf("home_pos = %s, want %s", got, pos)
		}
	}
	srv.RunLine("summon happy_ghast -50.5 70.5 0.5")
	checkHome("64", "[I; -51, 70, 0]")

	srv.RunLine("item replace entity " + ghast + " armor.body with white_harness")
	checkHome("32", "[I; -51, 70, 0]")
	srv.RunLine("tp " + ghast + " 49.5 70.5 0.5")
	checkHome("32", "[I; 49, 70, 0]")
	srv.RunLine("tp " + ghast + " 2.5 70.5 0.5")
	checkHome("32", "[I; 49, 70, 0]")
	srv.RunLine("tp " + ghast + " 1.5 70.5 0.5")
	checkHome("32", "[I; 1, 70, 0]")
}

// vanilla: HappyGhast.checkRestriction, PathfinderMob.whenLeashedTo
func TestGhastlingUsesTheLeashHomeWhileLeashed(t *testing.T) {
	t.Parallel()
	const watcher = "Watcher"
	srv, c := servertest.Join(t, servertest.MobTestConfig(), watcher, func(s *server.Server) {
		servertest.FreezeUntilHeld(t, s)
	})
	servertest.HoldTicks(t, srv)
	srv.RunLine("summon happy_ghast 3.5 64.5 0.5 {Age:-24000}")
	ghast := c.ExpectMobSpawn(protocol.EntityTypeHappyGhast)
	servertest.RunTicks(t, srv, 2)
	if got := savedField(t, srv, "happy_ghast", "home_radius"); got != "32" {
		t.Fatalf("ghastling's free home radius = %s, want 32", got)
	}

	giveLead(t, srv, watcher, 1)
	c.UseOn(ghast.EntityID)
	if _, holder := c.ExpectLinkPacket(); holder != c.PlayerEntityID {
		t.Fatalf("leash holder = %d, want %d", holder, c.PlayerEntityID)
	}
	servertest.RunTicks(t, srv, 2)
	if got := savedField(t, srv, "happy_ghast", "home_radius"); got != "9" {
		t.Errorf("ghastling's leashed home radius = %s, want 9", got)
	}
}

// vanilla: HappyGhast.checkRestriction, HappyGhast.removePassenger
func TestHappyGhastClearsHomeWhenItsLastRiderLeaves(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.MobTestConfig(), "Rider", func(s *server.Server) {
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
	servertest.RunTicks(t, srv, 2)
	checkRadius("64")

	srv.RunLine("item replace entity " + ghast + " armor.body with white_harness")
	srv.RunLine("ride " + pig + " mount " + ghast)
	servertest.RunTicks(t, srv, 2)
	checkRadius("64")

	srv.RunLine("ride Rider mount " + ghast)
	srv.RunLine("ride " + pig + " dismount")
	checkRadius("64")
	srv.RunLine("ride Rider dismount")
	checkCleared()

	servertest.RunTicks(t, srv, 2)
	checkRadius("32")
	srv.RunLine("ride " + pig + " mount " + ghast)
	srv.RunLine("ride " + pig + " dismount")
	checkCleared()
}
