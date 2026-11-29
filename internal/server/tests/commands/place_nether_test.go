package commands

import (
	"fmt"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

// netherCount counts the blocks of one kind within 16 blocks of (x, z) in the
// nether, by a fill that replaces it with barriers, a band of layers at
// a time to stay under the fill limit.
func netherCount(t *testing.T, srv *server.Server, x, z int, block string) int {
	t.Helper()
	total := 0
	for y := 0; y < 256; y += 16 {
		line := fmt.Sprintf("execute in minecraft:the_nether run fill %d %d %d %d %d %d minecraft:barrier replace %s", x-16, y, z-16, x+16, y+15, z+16, block)
		reply := srv.RunLine(line)
		if len(reply) != 1 {
			t.Fatalf("%q answered %v", line, reply)
		}
		var n int
		if _, err := fmt.Sscanf(reply[0].Plain(), "Successfully filled %d", &n); err == nil {
			total += n
		}
	}
	return total
}

// TestPlaceStructureBuildsNetherStructures checks that /place structure and
// /place jigsaw work in the Nether and build the nether's own structures.
// vanilla: PlaceCommand.placeStructure, PlaceCommand.placeJigsaw
func TestPlaceStructureBuildsNetherStructures(t *testing.T) {
	t.Parallel()
	servertest.LimitGeneration(t)
	srv, c := startPlaceWorldWith(t, map[string]nbt.Compound{"small": smallTemplate()})
	servertest.HoldTicks(t, srv)
	if reply := srv.RunLine("execute in minecraft:the_nether run forceload add -48 -48 48 48"); len(reply) != 1 {
		t.Fatalf("forceload answered %v", reply)
	}
	servertest.RunTicks(t, srv, 40)
	run := func(line string) string {
		reply := srv.RunLine(line)
		if len(reply) != 1 {
			t.Fatalf("%q answered %v", line, reply)
		}
		return reply[0].Plain()
	}
	if got := run("execute in minecraft:the_nether run place structure minecraft:nether_fossil 0 64 0"); !strings.HasPrefix(got, "Generated structure") {
		t.Fatalf("nether_fossil answered %q", got)
	}
	if n := netherCount(t, srv, 0, 0, "minecraft:bone_block"); n == 0 {
		t.Error("the fossil wrote no bone block")
	}
	if got := run("execute in minecraft:the_nether run place jigsaw minecraft:bastion/starts minecraft:empty 3 0 64 0"); !strings.HasPrefix(got, "Generated jigsaw") {
		t.Fatalf("bastion jigsaw answered %q", got)
	}
	if n := netherCount(t, srv, 0, 0, "minecraft:polished_blackstone_bricks") + netherCount(t, srv, 0, 0, "minecraft:blackstone"); n == 0 {
		t.Error("the jigsaw wrote no blackstone")
	}
	for _, id := range []string{"minecraft:bastion_remnant 32 64 32", "minecraft:ruined_portal_nether 32 64 -32"} {
		if got := run("execute in minecraft:the_nether run place structure " + id); !strings.HasPrefix(got, "Generated structure") {
			t.Errorf("%s answered %q", id, got)
		}
	}
	c.Disconnect()
}
