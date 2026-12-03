package commands

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: RideCommand.mount, Entity.startRiding, Warden.canRide, EntityTypes
func TestRideWardenAndNoSaveVehicles(t *testing.T) {
	t.Parallel()
	const operator = "Rider"
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), operator, servertest.OpsListing(t, operator))
	servertest.HoldTicks(t, srv)
	c.Settle()

	summon := func(line string) {
		c.ChatCommand(line)
		servertest.AwaitSystemChatSaying(t, c, "commands.summon.success")
	}

	// /ride forces a warden onto a pig, boat, minecart and fixture.
	summon(`summon warden 2.5 64 2.5 {NoAI:1b,Tags:["warden"]}`)
	for _, vehicle := range []struct {
		kind, data string
		x          float64
	}{
		{"pig", "NoAI:1b,", 2.5},
		{"oak_boat", "", 4.5},
		{"minecart", "", 6.5},
		{"armor_stand", "NoGravity:1b,", 8.5},
	} {
		summon(fmt.Sprintf(`summon %s %.1f 64 2.5 {%sTags:["%s"]}`, vehicle.kind, vehicle.x, vehicle.data, vehicle.kind))
		c.ChatCommand(fmt.Sprintf("ride @e[tag=warden,limit=1] mount @e[tag=%s,limit=1]", vehicle.kind))
		servertest.AwaitSystemChatSaying(t, c, "commands.ride.mount.success")
		c.ChatCommand("ride @e[tag=warden,limit=1] dismount")
		servertest.AwaitSystemChatSaying(t, c, "commands.ride.dismount.success")
	}

	// vanilla: SummonCommand.createEntity, EntityType.loadEntityRecursive
	summon(`summon leash_knot 10.5 64 2.5 {Tags:["leash_knot"],Passengers:[{id:"text_display",Tags:["knot_fixture"]},{id:"pig",NoAI:1b,Tags:["knot_mob"]}]}`)
	c.ChatCommand("execute if entity @e[type=leash_knot,tag=leash_knot]")
	servertest.AwaitCommandFeedbackText(t, c, "commands.execute.conditional.pass_count", servertest.NumberText(1))
	for _, tag := range []string{"knot_fixture", "knot_mob"} {
		c.ChatCommand("execute unless entity @e[tag=" + tag + "]")
		servertest.AwaitCommandFeedback(t, c, "commands.execute.conditional.pass")
	}

	// Vehicles with noSave() cannot be ridden by a fixture or a mob.
	summon(`summon marker 10.5 64 2.5 {Tags:["marker"]}`)
	summon(`summon lightning_bolt 10.5 64 2.5 {Tags:["lightning_bolt"]}`)
	srv.SpawnBobberEntity(10.5, 64, 2.5)
	for _, rider := range []string{"marker", "pig"} {
		for _, vehicle := range []string{"tag=leash_knot", "tag=lightning_bolt", "type=fishing_bobber"} {
			c.ChatCommand(fmt.Sprintf("ride @e[tag=%s,limit=1] mount @e[%s,limit=1]", rider, vehicle))
			servertest.AwaitSystemChatSaying(t, c, "commands.ride.mount.failure.generic")
		}
	}

	summon(`summon pig 12.5 64 2.5 {NoAI:1b,Tags:["pig_p"],Passengers:[{id:"warden",NoAI:1b,Tags:["warden_p"]}]}`)
	c.ChatCommand("execute as @e[tag=pig_p] on passengers if entity @s[tag=warden_p]")
	servertest.AwaitCommandFeedbackText(t, c, "commands.execute.conditional.pass_count", servertest.NumberText(1))

	// Natural boarding still checks whether the mob can ride.
	summon(`summon oak_boat 2.5 64 10.5 {Tags:["push_boat"]}`)
	summon(`summon warden 2.5 64 10.5 {NoAI:1b,Tags:["push_warden"]}`)
	summon(`summon oak_boat 8.5 64 10.5 {Tags:["push_boat_pig"]}`)
	summon(`summon pig 8.5 64 10.5 {NoAI:1b,Tags:["push_pig"]}`)
	servertest.RunTicks(t, srv, 1)
	c.ChatCommand("execute as @e[tag=push_boat_pig] on passengers if entity @s[tag=push_pig]")
	servertest.AwaitCommandFeedbackText(t, c, "commands.execute.conditional.pass_count", servertest.NumberText(1))
	c.ChatCommand("execute as @e[tag=push_boat] on passengers if entity @s[tag=push_warden]")
	servertest.ExpectNoSystemChat(t, c)
}
