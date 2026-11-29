package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

func hasTranslate(out []protocol.Text, key string) bool {
	for _, t := range out {
		if t.Translate == key || hasTranslate(t.Extra, key) {
			return true
		}
	}
	return false
}

// A marker seats nothing: /ride mount fails and its Passengers are dropped.
// vanilla: Marker.canAddPassenger, Marker.couldAcceptPassenger
func TestMarkerSeatsNoPassengers(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Start(t, servertest.BlockTestConfig())
	defer srv.HoldChunkInDimension(world.DimensionName, 0, 0)()
	servertest.HoldTicks(t, srv)
	const failed = "commands.ride.mount.failure.generic"
	srv.RunLine(`summon marker 2.5 64 2.5 {Tags:["V1"]}`)
	srv.RunLine(`summon text_display 2.5 64 2.5 {Tags:["P1"]}`)
	srv.RunLine(`summon villager 6.5 64 2.5 {NoAI:1b,Tags:["P2"]}`)
	if out := srv.RunLine(`ride @e[tag=P1,limit=1] mount @e[tag=V1,limit=1]`); !hasTranslate(out, failed) {
		t.Errorf("riding a marker with a display answered %+v, want %s", out, failed)
	}
	if out := srv.RunLine(`ride @e[tag=P2,limit=1] mount @e[tag=V1,limit=1]`); !hasTranslate(out, failed) {
		t.Errorf("riding a marker with a villager answered %+v, want %s", out, failed)
	}
	srv.RunLine(`summon marker 12.5 64 2.5 {Passengers:[{id:"minecraft:text_display",Tags:["P"]}]}`)
	for _, line := range []string{`execute if entity @e[tag=P]`, `execute on passengers if entity @e[tag=V1]`} {
		if out := srv.RunLine(line); hasTranslate(out, "commands.execute.conditional.pass") {
			t.Errorf("%s passed, want a failure", line)
		}
	}
}
