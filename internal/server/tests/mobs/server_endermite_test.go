package mobs

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// endermitesOf lists the endermites standing in the world.
func endermitesOf(srv *server.Server) []server.TestMob {
	var found []server.TestMob
	for _, m := range srv.Mobs() {
		if m.Kind == "minecraft:endermite" {
			found = append(found, m)
		}
	}
	return found
}

// pearlLandings throws one pearl per seed straight down from the player's
// feet, restoring their health after each landing, and returns the places
// the player stood at the throws that left an endermite behind, with the
// total thrown.
func pearlLandings(srv *server.Server, seeds int) (places []server.TestMob, thrown int) {
	for seed := int64(1); seed <= int64(seeds); seed++ {
		srv.SetHealth("Watcher", 20)
		before := len(endermitesOf(srv))
		at := srv.PlayerPosition("Watcher")
		srv.ThrowEnderPearlOf("Watcher", at.X, at.Y+1, at.Z, 0, 90, seed)
		srv.TickEntities(10)
		thrown++
		if found := endermitesOf(srv); len(found) > before {
			spawned := found[len(found)-1]
			spawned.X, spawned.Y, spawned.Z = spawned.X-at.X, spawned.Y-at.Y, spawned.Z-at.Z
			places = append(places, spawned)
		}
	}
	return places, thrown
}

func endermiteTests(t *testing.T, difficulty uint8) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := zombieTests(t, servertest.SpawningTestConfig())
	srv.SetDifficulty(difficulty)
	return srv, c
}

// TestAPearlLandingSpawnsAnEndermiteAtTheOwnersOldPlace checks the 5% roll:
// of 400 pearls some but far from all leave an endermite, standing where the
// thrower stood before the landing carried them off.
// vanilla: ThrownEnderpearl.onHit
func TestAPearlLandingSpawnsAnEndermiteAtTheOwnersOldPlace(t *testing.T) {
	t.Parallel()
	srv, _ := endermiteTests(t, 2)
	places, thrown := pearlLandings(srv, 400)
	if len(places) < 5 || len(places) > 45 {
		t.Fatalf("%d of %d landings left an endermite, want about 5%%", len(places), thrown)
	}
	for _, p := range places {
		if p.X != 0 || p.Y != 0 || p.Z != 0 {
			t.Errorf("an endermite stood %v,%v,%v from the owner's old place", p.X, p.Y, p.Z)
		}
	}
}

// TestAnEndermiteIsDiscardedAfterItsLifetime checks Endermite.life: 2400
// ticks and it is gone, unless it is persistent.
// vanilla: Endermite.aiStep
func TestAnEndermiteIsDiscardedAfterItsLifetime(t *testing.T) {
	t.Parallel()
	srv, _ := endermiteTests(t, 2)
	srv.SpawnMob("minecraft:endermite", 0.5, 64, 0.5)
	srv.SpawnMob("minecraft:endermite", 1.5, 64, 0.5)
	srv.TickMobs(2399)
	if got := len(endermitesOf(srv)); got != 2 {
		t.Fatalf("%d endermites after 2399 ticks, want 2", got)
	}
	srv.TickMobs(1)
	if got := len(endermitesOf(srv)); got != 0 {
		t.Errorf("%d endermites after 2400 ticks, want none", got)
	}
}

func TestAnEndermiteClimbsOutOfPowderSnow(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Watcher")
	servertest.HoldTicks(t, srv)

	for _, line := range []struct {
		command string
		reply   string
	}{
		{"forceload add 8 8", "commands.forceload.added.single"},
		{"fill 6 -61 6 10 -56 10 minecraft:glass", "commands.fill.success"},
		{"fill 7 -60 7 9 -56 9 minecraft:powder_snow", "commands.fill.success"},
		{"fill 6 -55 6 10 -53 10 minecraft:air", "commands.fill.success"},
		{`summon minecraft:endermite 8.5 -60 8.5 {PersistenceRequired:1b,attributes:[{id:"minecraft:movement_speed",base:0.0d}]}`, "commands.summon.success"},
	} {
		if out := srv.RunRconLine(line.command); len(out) != 1 || out[0].Translate != line.reply {
			t.Fatalf("%s: %v, want %s", line.command, out, line.reply)
		}
	}

	servertest.RunTicks(t, srv, 21)
	at21 := endermitesOf(srv)
	if len(at21) != 1 {
		t.Fatalf("%d endermites after 21 ticks, want one", len(at21))
	}
	const vanillaY = -56.19
	if y := at21[0].Y; math.Abs(y-vanillaY) > 0.25 {
		t.Errorf("endermite Y after 21 ticks = %.3f, want within 0.25 of vanilla's -56.19", y)
	}

	servertest.RunTicks(t, srv, 19)
	at40 := endermitesOf(srv)
	if len(at40) != 1 {
		t.Fatalf("%d endermites after 40 ticks, want one", len(at40))
	}
	t.Logf("endermite Y after 21 and 40 ticks: %.3f, %.3f", at21[0].Y, at40[0].Y)
	if y := at40[0].Y; y < -59 {
		t.Errorf("endermite Y after 40 ticks = %.3f, want above the bottom block at -60", y)
	}
}
