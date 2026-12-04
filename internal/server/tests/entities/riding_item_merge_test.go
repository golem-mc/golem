package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: Entity.rideTick, ItemEntity.tick, ItemEntity.mergeWithNeighbours
func TestRidingItemsMerge(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		xs, ys       [2]string
		ticks        int
		stillSplitAt int // ticks at which two entities must still exist; 0 for none
	}{
		{"level pair merges on the 40th tick", [2]string{"2.5", "3.0"}, [2]string{"69", "69"}, 40, 39},
		{"staggered pair, upper item first, merges on the second tick", [2]string{"2.5", "3.0"}, [2]string{"69.14", "68.87"}, 2, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, _ := servertest.Join(t, livingSavedConfig(), "Observer")
			servertest.HoldTicks(t, srv)

			run := func(command, key string) []string {
				t.Helper()
				got := srv.RunRconLine(command)
				if len(got) != 1 || got[0].Translate != key {
					t.Fatalf("%s = %v, want %s", command, plainFeedback(got), key)
				}
				return plainFeedback(got)
			}
			for i := range tc.xs {
				tag := string(rune('a' + i))
				run(`summon pig `+tc.xs[i]+` `+tc.ys[i]+` 3.5 {NoAI:1b,NoGravity:1b,Tags:["seat`+tag+`"]}`, "commands.summon.success")
				run(`summon item `+tc.xs[i]+` 70 3.5 {Item:{id:"minecraft:stone",count:1},PickupDelay:60s,Tags:["rider`+tag+`"]}`, "commands.summon.success")
				run("ride @e[tag=rider"+tag+",limit=1] mount @e[tag=seat"+tag+",limit=1]", "commands.ride.mount.success")
			}
			count := func(want string) {
				t.Helper()
				got := srv.RunRconLine("execute if entity @e[type=item]")
				if len(got) != 1 || got[0].Translate != "commands.execute.conditional.pass_count" || got[0].With[0].Plain() != want {
					t.Fatalf("items = %v, want %s", plainFeedback(got), want)
				}
			}
			if tc.stillSplitAt > 0 {
				servertest.RunTicks(t, srv, tc.stillSplitAt)
				count("2")
			}
			servertest.RunTicks(t, srv, tc.ticks-tc.stillSplitAt)
			count("1")
			got := srv.RunRconLine("data get entity @e[type=item,limit=1] Item.count")
			if len(got) != 1 || got[0].Translate != "commands.data.entity.query" || got[0].With[1].Plain() != "2" {
				t.Fatalf("survivor count = %v, want 2", plainFeedback(got))
			}
		})
	}
}
