package mobs

import (
	"github.com/golem-mc/golem/internal/server/servertest"

	"math"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	server "github.com/golem-mc/golem/internal/server"
)

func spawnerTests(t *testing.T, command string, before ...string) (*server.Server, *servertest.Client) {
	t.Helper()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, c := servertest.Dial(t, cfg, servertest.OpsListing(t, "Spawnwatcher"))
	c.Login("Spawnwatcher")
	c.Configure()
	c.SpawnedAt()
	c.SkipJoin()
	srv.StopTick()
	srv.SetDayTime(midnight)
	for _, b := range before {
		c.ChatCommand(b)
		c.ReadTicks(srv, 0, func(int32, []byte) bool { return false })
	}
	c.ChatCommand(command)
	servertest.ExpectBlockEntityData(t, c)
	return srv, c
}

func zombiesAround(t *testing.T, srv *server.Server) int {
	t.Helper()
	n := 0
	for _, m := range srv.Mobs() {
		if m.Kind != "minecraft:zombie" {
			t.Errorf("the spawner stood up a %s, want only its zombie", m.Kind)
			continue
		}
		n++
		if math.Abs(m.X-4.5) > 4 || math.Abs(m.Z-4.5) > 4 || m.Y < 63 || m.Y > 65 {
			t.Errorf("a zombie stands at (%.2f, %.2f, %.2f), outside the spawner's range", m.X, m.Y, m.Z)
		}
	}
	return n
}

func TestSpawnerSpawnsItsMobUpToTheCap(t *testing.T) {
	t.Parallel()
	srv, c := spawnerTests(t,
		`setblock 4 64 4 minecraft:spawner{Delay:0s,MinSpawnDelay:1s,MaxSpawnDelay:2s,SpawnData:{entity:{id:"minecraft:zombie"}}}`)
	for range 2000 {
		srv.TickBlockEntities()
		if n := zombiesAround(t, srv); n > 6 {
			t.Fatalf("%d zombies stand around the spawner, more than the 6 it may keep near", n)
		}
	}
	if n := zombiesAround(t, srv); n != 6 {
		t.Errorf("%d zombies stand around the spawner after 2000 ticks, want the cap of 6", n)
	}
	c.Disconnect()
}

func TestSpawnerCustomSpawnRulesReplaceTheDarknessCheck(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, rules string
		spawns      bool
	}{
		{"custom rules", `,custom_spawn_rules:{block_light_limit:[0,15],sky_light_limit:[0,15]}`, true},
		{"no custom rules", ``, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := spawnerTests(t,
				`setblock 4 64 4 minecraft:spawner{Delay:0s,MinSpawnDelay:1s,MaxSpawnDelay:2s,SpawnData:{entity:{id:"minecraft:zombie"}`+tc.rules+`}}`)
			srv.SetDayTime(6000)
			n := 0
			for range 300 {
				srv.TickBlockEntities()
				if n = zombiesAround(t, srv); n > 0 {
					break
				}
			}
			if (n > 0) != tc.spawns {
				t.Errorf("%d zombies at noon, want spawning=%v", n, tc.spawns)
			}
			c.Disconnect()
		})
	}
}

func TestSpawnerIdlesWithoutAPlayerOrTheRule(t *testing.T) {
	t.Parallel()
	t.Run("out of range", func(t *testing.T) {
		t.Parallel()
		srv, c := spawnerTests(t,
			`setblock 4 64 4 minecraft:spawner{Delay:0s,RequiredPlayerRange:2s,SpawnData:{entity:{id:"minecraft:zombie"}}}`)
		for range 1000 {
			srv.TickBlockEntities()
		}
		if n := zombiesAround(t, srv); n != 0 {
			t.Errorf("%d zombies came with the player outside the required range", n)
		}
		c.Disconnect()
	})
	t.Run("rule off", func(t *testing.T) {
		t.Parallel()
		srv, c := spawnerTests(t,
			`setblock 4 64 4 minecraft:spawner{Delay:0s,SpawnData:{entity:{id:"minecraft:zombie"}}}`)
		srv.SetGameRule("spawner_blocks_work", false)
		for range 1000 {
			srv.TickBlockEntities()
		}
		if n := zombiesAround(t, srv); n != 0 {
			t.Errorf("%d zombies came with spawner_blocks_work off", n)
		}
		c.Disconnect()
	})
}

func TestSpawnerIdlesForSpectatorsAndPeaceful(t *testing.T) {
	t.Parallel()
	for _, prep := range []string{"gamemode spectator", "difficulty peaceful"} {
		t.Run(prep, func(t *testing.T) {
			t.Parallel()
			srv, c := spawnerTests(t,
				`setblock 4 64 4 minecraft:spawner{Delay:0s,SpawnData:{entity:{id:"minecraft:zombie"}}}`, prep)
			for range 1000 {
				srv.TickBlockEntities()
			}
			if n := zombiesAround(t, srv); n != 0 {
				t.Errorf("%d zombies came after %q", n, prep)
			}
			c.Disconnect()
		})
	}
}

func TestSpawnerDelayRollHonorsEmptyPotentials(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, potentials string
		data             int
	}{
		{"explicit empty list", `,SpawnPotentials:[]`, 0},
		{"omitted list", ``, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := spawnerTests(t,
				`setblock 4 64 4 minecraft:spawner{Delay:-1s,MinSpawnDelay:20s,MaxSpawnDelay:20s,SpawnData:{entity:{id:"minecraft:pig"}}`+tc.potentials+`}`)
			c.Settle()
			srv.TickBlockEntities()
			actions, data := 0, 0
			c.SettleAndCollect(func(id int32, _ []byte) {
				switch id {
				case protocol.IDPlayBlockAction:
					actions++
				case protocol.IDPlayBlockEntityData:
					data++
				}
			})
			if actions != 1 || data != tc.data {
				t.Errorf("%d block actions and %d block entity data, want 1 and %d", actions, data, tc.data)
			}
			c.Disconnect()
		})
	}
}

func TestSpawnerSpawnsNonMobEntitiesUpToTheCap(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, entity string
		count        func(*server.Server) int
	}{
		{"tnt", `{id:"minecraft:tnt",fuse:1000}`, func(s *server.Server) int { return len(s.TNTsInDimension("minecraft:overworld")) }},
		{"armor stand", `{id:"minecraft:armor_stand"}`, func(s *server.Server) int { return s.ArmorStandCount() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := spawnerTests(t,
				`setblock 4 64 4 minecraft:spawner{Delay:0s,MinSpawnDelay:1s,MaxSpawnDelay:2s,SpawnData:{entity:`+tc.entity+`}}`)
			for range 200 {
				srv.TickBlockEntities()
				if n := tc.count(srv); n > 6 {
					t.Fatalf("%d entities stand around the spawner, more than the 6 it may keep near", n)
				}
			}
			if n := tc.count(srv); n != 6 {
				t.Errorf("%d entities stand around the spawner after 200 ticks, want the cap of 6", n)
			}
			c.Disconnect()
		})
	}
}
