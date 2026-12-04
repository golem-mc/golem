package entities

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

func mobY(t *testing.T, srv *server.Server, id int32) float64 {
	t.Helper()
	for _, m := range srv.Mobs() {
		if m.ID == id {
			return m.Y
		}
	}
	t.Fatalf("mob %d is gone", id)
	return 0
}

// A loaded chunk outside the simulation distance holds its mobs still until a
// player's simulation distance reaches it.
// vanilla: ServerLevel.tick, DistanceManager.inEntityTickingRange
func TestMobsBeyondTheSimulationDistanceStandStill(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = 10, 4
	srv, connect := servertest.Start(t, cfg)
	c := connect()
	c.ViewAsk = 10
	c.Join("Watcher")
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)

	far := srv.SpawnMob("minecraft:pig", 6*16+8.5, 84, 8.5)
	near := srv.SpawnMob("minecraft:pig", 2*16+8.5, 74, 8.5)
	servertest.RunTicks(t, srv, 40)
	if y := mobY(t, srv, far); y != 84 {
		t.Errorf("far pig y = %v, want it frozen at 84", y)
	}
	if y := mobY(t, srv, near); y > 64.5 {
		t.Errorf("near pig y = %v, want it landed", y)
	}

	c.MoveToGround(6*16+8.5, 64, 0.5, true)
	c.Settle()
	servertest.UntilTicks(t, srv, 40, "the far pig falls", func() bool {
		return mobY(t, srv, far) < 84
	})
}

func TestStandsAndMannequinsWaitForEntityTicking(t *testing.T) {
	t.Parallel()
	cfg := livingSavedConfig()
	cfg.LevelType = "minecraft:flat"
	srv, _ := servertest.Join(t, cfg, "Watcher")
	servertest.HoldTicks(t, srv)
	command := func(t *testing.T, line, key string) string {
		t.Helper()
		reply := srv.RunLine(line)
		if len(reply) != 1 || reply[0].Translate != key {
			t.Fatalf("%s returned %v, want %s", line, reply, key)
		}
		if key == "commands.data.entity.query" {
			if len(reply[0].With) != 2 {
				t.Fatalf("%s returned %v, want entity and value", line, reply)
			}
			return reply[0].With[1].Plain()
		}
		return ""
	}

	t.Run("unloaded until forced", func(t *testing.T) {
		loaded := func() bool { return srv.ChunkLoadedInDimension(world.DimensionName, 70008, 70008) }
		kinds := []string{"armor_stand", "mannequin"}
		for i, kind := range kinds {
			command(t, "summon "+kind+" 3.5 -55 3.5", "commands.summon.success")
			command(t, fmt.Sprintf("tp @e[type=%s,limit=1] %d -55 70008", kind, 70008+3*i), "commands.teleport.success.location.single")
		}
		if loaded() {
			t.Fatal("teleport destination is already loaded")
		}
		servertest.RunTicks(t, srv, 40)
		if loaded() {
			t.Fatal("teleport destination loaded before the force-load command")
		}
		command(t, "forceload add 70008 70008", "commands.forceload.added.single")
		servertest.UntilTicks(t, srv, 40, "the destination chunk loads", loaded)
		servertest.RunTicks(t, srv, 40)
		for _, kind := range kinds {
			t.Run(kind, func(t *testing.T) {
				if got := command(t, "data get entity @e[type="+kind+",limit=1] Pos[1]", "commands.data.entity.query"); got != "-60.0d" {
					t.Errorf("Pos[1] = %s, want -60.0d", got)
				}
			})
		}
	})

	t.Run("loaded beyond simulation distance", func(t *testing.T) {
		w := srv.OverworldWorld()
		pos := world.ChunkPos{X: 10, Z: 0}
		w.Acquire(pos)
		t.Cleanup(func() { w.Release(pos) })
		for i, kind := range []string{"armor_stand", "mannequin"} {
			t.Run(kind, func(t *testing.T) {
				command(t, fmt.Sprintf(`summon %s %.1f -55 8.5 {Tags:["far"],Motion:[0.125d,-0.125d,0.0d]}`, kind, 168.5+3*float64(i)), "commands.summon.success")
				query := "data get entity @e[type=" + kind + ",tag=far,limit=1] "
				const data = "commands.data.entity.query"
				beforePos, beforeMotion := command(t, query+"Pos", data), command(t, query+"Motion", data)
				servertest.RunTicks(t, srv, 20)
				if got := command(t, query+"Pos", data); got != beforePos {
					t.Errorf("Pos = %s after 20 ticks, want %s", got, beforePos)
				}
				if got := command(t, query+"Motion", data); got != beforeMotion {
					t.Errorf("Motion = %s after 20 ticks, want %s", got, beforeMotion)
				}
			})
		}
	})
}
