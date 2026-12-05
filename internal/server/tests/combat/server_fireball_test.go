package combat

import (
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

func fireballWall(t *testing.T, srv *server.Server, kind entity.ThrownKind, power int) {
	t.Helper()
	if srv.LaunchFireball(kind, 3.5, 65.5, 0.5, 1, 0, 0, 0, power) == 0 {
		t.Fatal("could not launch the projectile")
	}
	servertest.DriveTargetTicks(srv, 30)
}

func TestALargeFireballBlowsAHoleInSoftGround(t *testing.T) {
	t.Parallel()
	for _, griefing := range []bool{true, false} {
		srv, _ := flameScene(t)
		dirt := servertest.BlockState(t, "minecraft:dirt")
		srv.SetBlock(6, 65, 0, dirt)
		srv.SetGameRule("mob_griefing", griefing)

		fireballWall(t, srv, entity.ThrownLargeFireball, 1)

		want := dirt
		if griefing {
			want = 0
		}
		if got := srv.BlockAt(6, 65, 0); got != want {
			t.Errorf("mob_griefing %v: the dirt = %d, want %d", griefing, got, want)
		}
	}
}

func TestFireballsHurtAndIgniteTheMobTheyHit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		kind   entity.ThrownKind
		damage float64
		burns  bool
	}{
		{"small", entity.ThrownSmallFireball, 5, true},
		{"large", entity.ThrownLargeFireball, 6, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, _ := flameScene(t)
			srv.SetGameRule("mob_griefing", false)
			cow := srv.SpawnMob("minecraft:cow", 8.5, 64, 0.5)
			before, _ := srv.MobHealth(cow)

			if srv.LaunchFireball(tc.kind, 3.5, 65.0, 0.5, 1, 0, 0, 0, 1) == 0 {
				t.Fatal("could not launch")
			}
			servertest.DriveTargetTicks(srv, 30)

			after, _ := srv.MobHealth(cow)
			if before-after < tc.damage {
				t.Errorf("health %v -> %v, want at least %v lost", before, after, tc.damage)
			}
			if burning := srv.MobFireTicks(cow) > 0; burning != tc.burns {
				t.Errorf("burning = %v, want %v", burning, tc.burns)
			}
		})
	}
}

func TestAWitherSkullWithersByDifficulty(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		difficulty uint8
		duration   int32
	}{
		{"easy", rules.DifficultyEasy, 0},
		{"normal", rules.DifficultyNormal, 200},
		{"hard", rules.DifficultyHard, 800},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, _ := flameScene(t)
			srv.SetDifficulty(tc.difficulty)
			srv.SetGameRule("mob_griefing", false)
			cow := srv.SpawnMob("minecraft:cow", 8.5, 64, 0.5)

			if srv.LaunchFireball(entity.ThrownWitherSkull, 3.5, 65.0, 0.5, 1, 0, 0, 0, 1) == 0 {
				t.Fatal("could not launch")
			}
			servertest.DriveTargetTicks(srv, 30)

			duration, amplifier, ok := srv.MobEffectOf(cow, "minecraft:wither")
			if tc.duration == 0 {
				if ok {
					t.Errorf("withered on easy: %d", duration)
				}
				return
			}
			if !ok || duration < tc.duration-40 || duration > tc.duration || amplifier != 1 {
				t.Errorf("wither = %d x%d (%v), want about %d at level 2", duration, amplifier, ok, tc.duration)
			}
		})
	}
}

func TestASmallFireballIgnitesAndHurtsAPlayer(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.SurvivalTestConfig(), "Actor")
	c.MoveTo(6.5, 64, 0.5, 0, 0)
	servertest.WaitFor(t, srv, 200, func() bool { return srv.PlayerPosition("Actor").X == 6.5 })
	srv.StopTick()
	srv.SetGameRule("mob_griefing", false)

	if srv.LaunchFireball(entity.ThrownSmallFireball, 3.5, 65.0, 0.5, 1, 0, 0, 0, 1) == 0 {
		t.Fatal("could not launch")
	}
	servertest.DriveTargetTicks(srv, 30)

	if hp := srv.PlayerHealth("Actor"); hp != 15 {
		t.Errorf("health = %v, want 15", hp)
	}
	if srv.PlayerFire("Actor") <= 0 {
		t.Error("the player is not burning")
	}
}

func fireballChunks(t *testing.T, columns ...[2]int32) *server.Server {
	t.Helper()
	srv := servertest.NewTestServer(t, servertest.BlockTestConfig())
	srv.StopTick()
	for _, c := range columns {
		t.Cleanup(srv.HoldChunk(c[0], c[1]))
	}
	srv.SetGameRule("mob_griefing", false)
	return srv
}

func spawnScaledCow(t *testing.T, srv *server.Server, x, y, z float64) int32 {
	t.Helper()
	cow := srv.SpawnMobTagged("minecraft:cow", x, y, z, nbt.Compound{
		"NoAI":      nbt.Byte(1),
		"NoGravity": nbt.Byte(1),
		"attributes": nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
			nbt.Compound{"id": nbt.String("minecraft:scale"), "base": nbt.Double(16)},
		}},
	})
	if cow == 0 {
		t.Fatal("the cow was refused")
	}
	srv.TickMobs(1)
	return cow
}

func scaledCowFlight(t *testing.T, fz, cz float64) (before, after float64) {
	t.Helper()
	srv := fireballChunks(t, [2]int32{17, int32(fz)}, [2]int32{24, int32(cz)})
	cow := spawnScaledCow(t, srv, 24.5, 64, cz)
	before, _ = srv.MobHealth(cow)
	if srv.LaunchFireball(entity.ThrownSmallFireball, 17.25, 65.0, fz, 1, 0, 0, 0, 1) == 0 {
		t.Fatal("could not launch")
	}
	srv.TickEntities(1)
	after, _ = srv.MobHealth(cow)
	return before, after
}

func TestAFireballHitsAScaledMobWhoseCentreIsOffTheFlight(t *testing.T) {
	t.Parallel()
	if before, after := scaledCowFlight(t, 0.5, 6.5); after >= before {
		t.Errorf("health %v -> %v, want the fireball to hurt it", before, after)
	}
}

func TestAFireballSkipsAScaledMobFiledBeyondTheSectionPadding(t *testing.T) {
	t.Parallel()
	if before, after := scaledCowFlight(t, 12.8, 16.5); after != before {
		t.Errorf("health %v -> %v, want the cow skipped", before, after)
	}
}

func TestAFireballReachesAScaledMobFiledInTheChunkItsOwnBoxPadsInto(t *testing.T) {
	t.Parallel()
	if before, after := scaledCowFlight(t, 12.86, 16.5); after >= before {
		t.Errorf("health %v -> %v, want the fireball to hurt it", before, after)
	}
}

func TestAFireballFlightQueriesTheSectionsItPadsInto(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		cowX, cowY  float64
		flightY     float64
		accelerated bool
		wantHurt    bool
	}{
		{"section below the padding is skipped", 24.5, 64, 85, false, false},
		{"section above the flight is skipped", 24.5, 80, 79, false, false},
		{"section four blocks below is reached", 24.5, 64, 83, false, true},
		{"saved acceleration reaches a mob in one tick", 12.5, 64, 65, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var srv *server.Server
			var cow int32
			if tt.accelerated {
				srv = fireballChunks(t, [2]int32{0, 0})
				cow = srv.SpawnMob("minecraft:cow", tt.cowX, tt.cowY, 0.5)
			} else {
				srv = fireballChunks(t, [2]int32{17, 0}, [2]int32{24, 0})
				cow = spawnScaledCow(t, srv, tt.cowX, tt.cowY, 0.5)
			}
			before, _ := srv.MobHealth(cow)
			if tt.accelerated {
				srv.LaunchAcceleratedFireball(entity.ThrownSmallFireball, 3.5, tt.flightY, 0.5, 1, 0, 0, 10)
			} else if srv.LaunchFireball(entity.ThrownSmallFireball, 17.25, tt.flightY, 0.5, 1, 0, 0, 0, 1) == 0 {
				t.Fatal("could not launch")
			}
			srv.TickEntities(1)
			if after, _ := srv.MobHealth(cow); (after < before) != tt.wantHurt {
				t.Errorf("health %v -> %v, want hurt %v", before, after, tt.wantHurt)
			}
		})
	}
}

func TestAFireballSparesItsOwnersFellowPassengerFiledOutOfReach(t *testing.T) {
	t.Parallel()
	srv := fireballChunks(t, [2]int32{16, 12}, [2]int32{24, 16})
	cow := spawnScaledCow(t, srv, 24.5, 64, 16.5)
	boat := srv.SpawnBoat(24.5, 64, 16.5, "minecraft:oak_boat")
	owner := srv.SpawnMob("minecraft:cow", 24.5, 64, 16.5)
	if boat == 0 || owner == 0 || !srv.MountMobOnBoat(owner, boat) || !srv.MountMobOnBoat(cow, boat) {
		t.Fatal("could not seat the thrower and the cow")
	}
	before, _ := srv.MobHealth(cow)
	if srv.LaunchFireball(entity.ThrownSmallFireball, 16.1, 65.0, 12.0, 1, 0, 1, owner, 1) == 0 {
		t.Fatal("could not launch")
	}
	srv.TickEntities(10)
	if after, _ := srv.MobHealth(cow); after != before {
		t.Errorf("health %v -> %v, want the thrower's fellow passenger spared", before, after)
	}
}
