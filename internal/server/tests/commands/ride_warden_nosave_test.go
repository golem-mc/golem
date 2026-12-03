package commands

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

func hasTranslateKey(out []protocol.Text, key string) bool {
	for _, t := range out {
		if t.Translate == key || hasTranslateKey(t.Extra, key) {
			return true
		}
	}
	return false
}

// /ride forces a warden into a seat (mob, boat, minecart, fixture) and a
// Passengers tag loads a warden onto a pig, while a boat's natural push still
// refuses the warden; vehicles whose type is noSave() (leash_knot,
// lightning_bolt, fishing_bobber) cannot be ridden.
// vanilla: RideCommand.mount, Entity.startRiding, Warden.canRide, EntityTypes
func TestRideWardenAndNoSaveVehicles(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Start(t, servertest.BlockTestConfig())
	defer srv.HoldChunkInDimension(world.DimensionName, 0, 0)()
	servertest.HoldTicks(t, srv)

	const (
		mounted = "commands.ride.mount.success"
		failed  = "commands.ride.mount.failure.generic"
		passed  = "commands.execute.conditional.pass_count"
	)

	// /ride forces a warden onto a pig, boat, minecart and fixture.
	srv.RunLine(`summon warden 2.5 64 2.5 {NoAI:1b,Tags:["warden"]}`)
	srv.RunLine(`summon pig 2.5 64 2.5 {NoAI:1b,Tags:["pig"]}`)
	if out := srv.RunLine(`ride @e[tag=warden,limit=1] mount @e[tag=pig,limit=1]`); !hasTranslateKey(out, mounted) {
		t.Errorf("ride warden mount pig = %+v, want %s", out, mounted)
	}
	srv.RunLine(`ride @e[tag=warden,limit=1] dismount`)

	srv.RunLine(`summon oak_boat 4.5 64 2.5 {Tags:["boat"]}`)
	if out := srv.RunLine(`ride @e[tag=warden,limit=1] mount @e[tag=boat,limit=1]`); !hasTranslateKey(out, mounted) {
		t.Errorf("ride warden mount boat = %+v, want %s", out, mounted)
	}
	srv.RunLine(`ride @e[tag=warden,limit=1] dismount`)

	srv.RunLine(`summon minecart 6.5 64 2.5 {Tags:["cart"]}`)
	if out := srv.RunLine(`ride @e[tag=warden,limit=1] mount @e[tag=cart,limit=1]`); !hasTranslateKey(out, mounted) {
		t.Errorf("ride warden mount minecart = %+v, want %s", out, mounted)
	}
	srv.RunLine(`ride @e[tag=warden,limit=1] dismount`)

	srv.RunLine(`summon armor_stand 8.5 64 2.5 {NoGravity:1b,Tags:["stand"]}`)
	if out := srv.RunLine(`ride @e[tag=warden,limit=1] mount @e[tag=stand,limit=1]`); !hasTranslateKey(out, mounted) {
		t.Errorf("ride warden mount armor_stand = %+v, want %s", out, mounted)
	}
	srv.RunLine(`ride @e[tag=warden,limit=1] dismount`)

	// Vehicles with noSave() cannot be ridden by a fixture or a mob.
	srv.RunLine(`summon marker 10.5 64 2.5 {Tags:["marker"]}`)
	srv.RunLine(`summon leash_knot 10.5 64 2.5 {Tags:["leash_knot"]}`)
	srv.RunLine(`summon lightning_bolt 10.5 64 2.5 {Tags:["lightning_bolt"]}`)
	srv.SpawnBobberEntity(10.5, 64, 2.5)
	for _, tc := range []struct {
		name string
		line string
	}{
		{"marker on leash_knot", `ride @e[tag=marker,limit=1] mount @e[tag=leash_knot,limit=1]`},
		{"marker on lightning_bolt", `ride @e[tag=marker,limit=1] mount @e[tag=lightning_bolt,limit=1]`},
		{"marker on fishing_bobber", `ride @e[tag=marker,limit=1] mount @e[type=fishing_bobber,limit=1]`},
		{"pig on leash_knot", `ride @e[tag=pig,limit=1] mount @e[tag=leash_knot,limit=1]`},
		{"pig on lightning_bolt", `ride @e[tag=pig,limit=1] mount @e[tag=lightning_bolt,limit=1]`},
		{"pig on fishing_bobber", `ride @e[tag=pig,limit=1] mount @e[type=fishing_bobber,limit=1]`},
	} {
		if out := srv.RunLine(tc.line); !hasTranslateKey(out, failed) {
			t.Errorf("%s = %+v, want %s", tc.name, out, failed)
		}
	}

	// A warden in a Passengers tag of a summoned pig ends up riding it.
	srv.RunLine(`summon pig 12.5 64 2.5 {NoAI:1b,Tags:["pig_p"],Passengers:[{id:"warden",NoAI:1b,Tags:["warden_p"]}]}`)
	if out := srv.RunLine(`execute as @e[tag=pig_p] on passengers if entity @s[tag=warden_p]`); !hasTranslateKey(out, passed) {
		t.Errorf("execute on passengers for summoned pig with warden = %+v, want %s", out, passed)
	}

	// A warden pushed into a boat by the boat's push still does not board,
	// while a pig in the same setup does.
	srv.RunLine(`forceload add 0 0`)
	srv.RunLine(`summon oak_boat 2.5 64 10.5 {Tags:["push_boat"]}`)
	srv.RunLine(`summon warden 2.5 64 10.5 {NoAI:1b,Tags:["push_warden"]}`)
	srv.RunLine(`summon oak_boat 8.5 64 10.5 {Tags:["push_boat_pig"]}`)
	srv.RunLine(`summon pig 8.5 64 10.5 {NoAI:1b,Tags:["push_pig"]}`)
	servertest.RunTicks(t, srv, 10)
	if out := srv.RunLine(`execute as @e[tag=push_boat_pig] on passengers if entity @s[tag=push_pig]`); !hasTranslateKey(out, passed) {
		t.Fatalf("control pig did not board boat via boat push: %+v", out)
	}
	if out := srv.RunLine(`execute as @e[tag=push_boat] on passengers if entity @s[tag=push_warden]`); hasTranslateKey(out, passed) {
		t.Errorf("warden boarded boat via boat push, want it to stay out")
	}
}
