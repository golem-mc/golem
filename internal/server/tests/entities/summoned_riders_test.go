package entities

import (
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: SummonCommand.createEntity, EntityType.loadPassengersRecursive,
// Entity.startRiding, Entity.positionRider
func TestSummonedVehiclesSeatTheirPassengers(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Rider", servertest.OpsListing(t, "Rider"))
	servertest.HoldTicks(t, srv)
	c.Settle()

	c.ChatCommand(`summon armor_stand 3.5 64 3.5 {NoGravity:1b,Passengers:[{id:"minecraft:pig",NoAI:1b,NoGravity:1b,Tags:["stand_pig"]}]}`)
	c.ChatCommand(`summon mannequin 6.5 64 3.5 {NoGravity:1b,Passengers:[{id:"minecraft:pig",NoAI:1b,NoGravity:1b,Tags:["man_pig"]},{id:"minecraft:text_display",Tags:["man_text"]}]}`)
	c.ChatCommand(`summon oak_boat 9.5 64 3.5 {NoGravity:1b,Passengers:[{id:"minecraft:text_display",Tags:["boat_text"]}]}`)
	c.ChatCommand(`summon minecart 12.5 64 3.5 {Passengers:[{id:"minecraft:marker",Tags:["cart_marker"]}]}`)
	c.ChatCommand(`summon chest_minecart 15.5 64 3.5 {Passengers:[{id:"minecraft:interaction",Tags:["chest_hit"]}]}`)
	c.Settle()
	servertest.RunTicks(t, srv, 3)
	c.Settle()

	for _, tag := range []string{"stand_pig", "man_pig", "man_text", "boat_text", "cart_marker", "chest_hit"} {
		c.ChatCommand("execute if entity @e[tag=" + tag + "]")
		c.ExpectCommandFeedbackText("commands.execute.conditional.pass_count", protocol.Text{Number: new(int64(1))})
	}
	for selector, want := range map[string]string{
		"@e[tag=stand_pig,limit=1]":   "65.97",
		"@e[tag=man_pig,limit=1]":     "65.79",
		"@e[tag=man_text,limit=1]":    "65.79",
		"@e[tag=boat_text,limit=1]":   "64.1",
		"@e[tag=cart_marker,limit=1]": "64.1",
	} {
		if got := livingData(t, c, selector, "Pos[1]"); !strings.HasPrefix(got, want) {
			t.Errorf("%s y = %s, want %s", selector, got, want)
		}
	}
	for _, vehicle := range []string{"oak_boat", "armor_stand", "mannequin", "minecart", "chest_minecart"} {
		c.ChatCommand("execute as @e[type=" + vehicle + "] on passengers run summon marker ~ ~ ~ {Tags:[\"seen\"]}")
		c.Settle()
	}
	c.ChatCommand("execute if entity @e[type=marker,tag=seen]")
	c.ExpectCommandFeedbackText("commands.execute.conditional.pass_count", protocol.Text{Number: new(int64(6))})

	c.ChatCommand(`summon villager 18.5 64 3.5 {NoAI:1b,NoGravity:1b,Tags:["vil"]}`)
	c.Settle()
	c.ChatCommand(`ride @e[tag=vil,limit=1] mount @e[type=armor_stand,limit=1]`)
	servertest.AwaitSystemChatSaying(t, c, "commands.ride.mount.success")
	if got := livingData(t, c, "@e[type=armor_stand,limit=1]", "Passengers"); !strings.Contains(got, "minecraft:pig") {
		t.Errorf("armor stand Passengers = %s", got)
	}
	c.ChatCommand(`ride @e[tag=vil,limit=1] dismount`)
	servertest.AwaitSystemChatSaying(t, c, "commands.ride.dismount.success")
}
