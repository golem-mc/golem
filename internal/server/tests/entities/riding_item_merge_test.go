package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: Entity.rideTick, ItemEntity.tick, ItemEntity.mergeWithNeighbours
func TestRidingItemsMerge(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, livingSavedConfig(), "Observer")
	servertest.HoldTicks(t, srv)

	run := func(command, key string) {
		t.Helper()
		got := srv.RunRconLine(command)
		if len(got) != 1 || got[0].Translate != key {
			t.Fatalf("%s = %v, want %s", command, plainFeedback(got), key)
		}
	}
	for i, x := range []string{"2.5", "3.0"} {
		run(`summon pig `+x+` 68 3.5 {NoAI:1b,NoGravity:1b,Tags:["seat"]}`, "commands.summon.success")
		run(`summon item `+x+` 69 3.5 {Item:{id:"minecraft:stone",count:1},PickupDelay:60s,Tags:["rider`+string(rune('a'+i))+`"]}`, "commands.summon.success")
		run("ride @e[tag=rider"+string(rune('a'+i))+",limit=1] mount @e[tag=seat,limit=1,sort=nearest,x="+x+",y=68,z=3.5]", "commands.ride.mount.success")
	}
	servertest.RunTicks(t, srv, 45)
	run("kill @e[type=item]", "commands.kill.success.single")
}
