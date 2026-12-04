package storage

import (
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

// vanilla: Entity.saveWithoutId, Entity.load
func TestABurningItemKeepsItsFireAcrossARestart(t *testing.T) {
	t.Parallel()
	again, _ := restartAround(t, func(srv *server.Server) {
		out := srv.RunRconLine(`summon item 4.5 68 4.5 {Item:{id:"minecraft:stone",count:1},NoGravity:1b,PickupDelay:32767s,Fire:101s}`)
		if len(out) != 1 || out[0].Translate != "commands.summon.success" {
			t.Fatalf("summon item = %+v, want success", out)
		}
		servertest.RunTicks(t, srv, 1)
	}, func(level string) {
		servertest.EntityFileIs(t, level, world.ChunkPos{}, "minecraft:item", func(data nbt.Compound) {
			if got := data["Fire"]; got != nbt.Short(100) {
				t.Errorf("saved Fire = %v, want 100s", got)
			}
		})
	})

	const query = "data get entity @e[type=item,limit=1] Fire"
	servertest.UntilTicks(t, again, 20, "the saved item to load", func() bool {
		out := again.RunRconLine(query)
		if len(out) != 1 || out[0].Translate != "commands.data.entity.query" || len(out[0].With) != 2 {
			return false
		}
		if fire := out[0].With[1].Plain(); fire != "100s" && fire != "99s" {
			t.Errorf("reloaded Fire = %s, want 100s or 99s after one tick", fire)
		}
		return true
	})
}
