package commands

import (
	"fmt"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

// vanilla: EntityDataAccessor.getData, Entity.saveAsPassenger
func TestDataGetOmitsPassengerPluginData(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Alice")
	servertest.HoldTicks(t, srv)
	const zombie = `id:"minecraft:zombie",NoAI:1b,NoGravity:1b`
	const metadata = `,"Paper.SpawnReason":"COMMAND","Paper.Origin":[4.5d,64d,4.5d]`
	for i, tc := range []struct{ vehicle, riders string }{
		{"oak_boat", `{` + zombie + metadata + `},{id:"minecraft:text_display"` + metadata + `}`},
		{"minecart", `{` + zombie + metadata + `}`},
		{"armor_stand", `{` + zombie + metadata + `}`},
		{"pig", `{` + zombie + `},{id:"minecraft:armor_stand"` + metadata + `}`},
	} {
		t.Run(tc.vehicle, func(t *testing.T) {
			line := fmt.Sprintf(`summon %s %d.5 64 4.5 {NoAI:1b,NoGravity:1b,Passengers:[%s]}`, tc.vehicle, 2+3*i, tc.riders)
			if out := srv.RunRconLine(line); len(out) != 1 || out[0].Translate != "commands.summon.success" {
				t.Fatalf("summon %s: %+v", tc.vehicle, out)
			}
			assertPassengerQuery(t, srv, tc.vehicle, "Passengers[0]", "minecraft:zombie")
			if tc.vehicle == "pig" {
				assertPassengerQuery(t, srv, tc.vehicle, "Passengers[1]", "minecraft:armor_stand")
			}
			if tc.vehicle == "oak_boat" {
				const query = "data get entity @e[type=oak_boat,limit=1] Passengers[1].id"
				out := srv.RunRconLine(query)
				if len(out) != 1 || out[0].Translate != "commands.data.entity.query" ||
					len(out[0].With) != 2 || out[0].With[1].Plain() != `"minecraft:text_display"` {
					t.Fatalf("%s: %+v", query, out)
				}
				assertPassengerQuery(t, srv, tc.vehicle, "Passengers[1]", "minecraft:text_display")
			}
		})
	}
}

func TestDataGetOmitsCarriedPassengerPluginData(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	pos := world.ChunkPos{}
	kinds := []string{"minecraft:pig", "minecraft:oak_boat", "minecraft:minecart"}
	saved := make([]nbt.Compound, 0, len(kinds))
	for i, kind := range kinds {
		// These kinds are carried as saved compounds when nested in a mob or vehicle.
		tag, err := nbt.ParseSNBT(fmt.Sprintf(`{id:%q,Pos:[%d.5d,64d,4.5d],NoAI:1b,NoGravity:1b,
			Passengers:[{id:"minecraft:falling_block","Paper.SpawnReason":"CUSTOM","Paper.Origin":[1d,2d,3d],
			Passengers:[{id:"minecraft:item","Paper.SpawnReason":"COMMAND","Paper.Origin":[4d,5d,6d]}]}]}`,
			kind, 2+3*i))
		if err != nil {
			t.Fatal(err)
		}
		tag["UUID"] = servertest.UuidWords(servertest.FixtureUUID(4, 3, 2, int32(i+1)))
		saved = append(saved, tag)
	}
	servertest.PlantChunkEntities(t, cfg.LevelName, pos, saved...)
	srv, _ := servertest.Join(t, cfg, "Alice")
	servertest.HoldTicks(t, srv)
	servertest.UntilTicks(t, srv, 20, "saved vehicles wake", func() bool {
		for _, kind := range kinds {
			if len(srv.SelectedEntities(kind)) != 1 {
				return false
			}
		}
		return true
	})
	for _, kind := range kinds {
		assertPassengerQuery(t, srv, kind, "Passengers[0]", "minecraft:falling_block")
		assertPassengerQuery(t, srv, kind, "Passengers[0].Passengers[0]", "minecraft:item")
	}
	srv.FlushMobs()
	for i, kind := range kinds {
		servertest.EntityFileIs(t, cfg.LevelName, pos, kind, func(tag nbt.Compound) {
			if got, want := tag["Passengers"], saved[i]["Passengers"]; !nbt.Equal(got, want) {
				t.Errorf("saved %s passengers = %s, want %s", kind, nbt.Stringify(got), nbt.Stringify(want))
			}
		})
	}
}

func assertPassengerQuery(t *testing.T, srv *server.Server, vehicle, path, wantID string) {
	t.Helper()
	line := "data get entity @e[type=" + vehicle + ",limit=1] " + path
	out := srv.RunRconLine(line)
	if len(out) != 1 || out[0].Translate != "commands.data.entity.query" || len(out[0].With) != 2 {
		t.Fatalf("%s: %+v", line, out)
	}
	text := out[0].With[1].Plain()
	rider, err := nbt.ParseSNBT(text)
	if err != nil {
		t.Fatalf("parse passenger NBT %q: %v", text, err)
	}
	if got := rider["id"]; got != nbt.String(wantID) {
		t.Errorf("%s id = %v, want %s", line, got, wantID)
	}
	for key := range rider {
		if strings.HasPrefix(key, "Paper.") {
			t.Errorf("%s includes %q", line, key)
		}
	}
}
