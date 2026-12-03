package commands

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

const templateDoorFixtures = "testdata/template_doors"

// TestPlaceTemplateDoorTicks compares the original door templates to vanilla
// 26.3 region snapshots, taken after each frozen single tick. The volume spans
// the template and one cell on each face to include blocks pushed outside it.
// Random ticks are disabled to make leaf decay independent of the seed.
// vanilla: StructureTemplate.placeInWorld, ServerLevel.tick
func TestPlaceTemplateDoorTicks(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"door_4x4", "door_shinji"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkTemplateDoorTicks(t, name)
		})
	}
}

func checkTemplateDoorTicks(t *testing.T, name string) {
	t.Helper()
	volume := readTemplateDoorSnapshots(t, name)
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	cfg.LevelType = "minecraft:flat"
	cfg.GenerateStructures = false
	structures := filepath.Join(cfg.LevelName, "generated", "rstest", "structure")
	raw, err := os.ReadFile(filepath.Join(templateDoorFixtures, name+".nbt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(structures, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(structures, name+".nbt"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"),
		func(srv *server.Server) {
			servertest.FreezeUntilHeld(t, srv)
			srv.SetGameRuleValue("random_tick_speed", 0)
		})
	servertest.HoldTicks(t, srv)

	x, y, z := volume.Origin[0], volume.Origin[1], volume.Origin[2]
	c.ChatCommand(fmt.Sprintf("forceload add %d %d %d %d", x-1, z-1, x+volume.Size[0], z+volume.Size[2]))
	id := "rstest:" + name
	c.ChatCommand(fmt.Sprintf("place template %s %d %d %d", id, x, y, z))
	expectPlaced(t, c, "commands.place.template.success", id, int64(x), int64(y), int64(z))

	width, height, depth := volume.Size[0]+2, volume.Size[1]+2, volume.Size[2]+2
	want := make([]uint16, width*height*depth)
	for tick, delta := range volume.Ticks {
		if tick != 0 {
			servertest.RunTicks(t, srv, 1)
		}
		for _, change := range delta {
			want[change[0]] = volume.states[change[1]]
		}
		mismatches := 0
		for i, state := range want {
			dx, dy, dz := int32(i)%width-1, int32(i)/(width*depth)-1, int32(i)/width%depth-1
			if got := srv.BlockAt(x+dx, y+dy, z+dz); got != state {
				if mismatches < 8 {
					gotName, gotProps := servertest.StateProps(got)
					wantName, wantProps := servertest.StateProps(state)
					t.Errorf("tick %d, relative (%d,%d,%d): got %s %v, want %s %v", tick, dx, dy, dz, gotName, gotProps, wantName, wantProps)
				}
				mismatches++
			}
		}
		if mismatches != 0 {
			t.Fatalf("tick %d: %d block states differ from vanilla", tick, mismatches)
		}
	}
}

// templateDoorSnapshots starts with an air-filled volume and records each
// changed cell as a pair of its volume index and palette index.
type templateDoorSnapshots struct {
	Origin  [3]int32
	Size    [3]int32
	Palette []string
	Ticks   [][][2]int
	states  []uint16
}

func readTemplateDoorSnapshots(t *testing.T, name string) templateDoorSnapshots {
	t.Helper()
	f, err := os.Open(filepath.Join(templateDoorFixtures, name+".json.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	var volume templateDoorSnapshots
	if err := json.NewDecoder(z).Decode(&volume); err != nil {
		t.Fatal(err)
	}
	if len(volume.Ticks) != 101 {
		t.Fatalf("snapshot contains %d ticks, want 101 including placement", len(volume.Ticks))
	}
	for _, entry := range volume.Palette {
		name, tail, hasProps := strings.Cut(entry, "[")
		props := map[string]string{}
		if hasProps {
			for pair := range strings.SplitSeq(strings.TrimSuffix(tail, "]"), ",") {
				key, value, _ := strings.Cut(pair, "=")
				props[key] = value
			}
		}
		state, ok := registry.FindState("minecraft:"+name, props)
		if !ok {
			t.Fatalf("unknown palette state %q", entry)
		}
		volume.states = append(volume.states, state)
	}
	return volume
}
