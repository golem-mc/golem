package entities

import (
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: Entity.canAddPassenger, Entity.startRiding, Entity.positionRider,
// EntityType.loadPassengersRecursive
func TestItemTntAndCrystalSeatTheirPassengers(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Rider", servertest.OpsListing(t, "Rider"))
	servertest.HoldTicks(t, srv)
	c.Settle()

	c.ChatCommand(`summon item 3.5 64 3.5 {Item:{id:"minecraft:stone",count:1},NoGravity:1b,PickupDelay:32767,Age:-32768,Passengers:[{id:"minecraft:text_display",Tags:["it_text"]},{id:"minecraft:pig",NoAI:1b,NoGravity:1b,Tags:["it_pig"]}]}`)
	c.ChatCommand(`summon tnt 6.5 64 3.5 {fuse:32000,NoGravity:1b,Passengers:[{id:"minecraft:text_display",Tags:["tnt_text"]},{id:"minecraft:pig",NoAI:1b,NoGravity:1b,Tags:["tnt_pig"]}]}`)
	c.ChatCommand(`summon end_crystal 9.5 64 3.5 {ShowBottom:0b,Passengers:[{id:"minecraft:text_display",Tags:["ec_text"]},{id:"minecraft:pig",NoAI:1b,NoGravity:1b,Tags:["ec_pig"]}]}`)
	c.Settle()
	servertest.RunTicks(t, srv, 3)
	c.Settle()

	for selector, want := range map[string]string{
		"@e[tag=it_text,limit=1]":  "64.25",
		"@e[tag=it_pig,limit=1]":   "64.25",
		"@e[tag=tnt_text,limit=1]": "64.98",
		"@e[tag=tnt_pig,limit=1]":  "64.98",
		"@e[tag=ec_text,limit=1]":  "66",
		"@e[tag=ec_pig,limit=1]":   "66",
	} {
		if got := livingData(t, c, selector, "Pos[1]"); !strings.HasPrefix(got, want) {
			t.Errorf("%s y = %s, want %s", selector, got, want)
		}
	}
	for _, vehicle := range []string{"item", "tnt", "end_crystal"} {
		c.ChatCommand("execute as @e[type=" + vehicle + "] on passengers run summon marker ~ ~ ~ {Tags:[\"seen\"]}")
		c.Settle()
	}
	c.ChatCommand("execute if entity @e[type=marker,tag=seen]")
	c.ExpectCommandFeedbackText("commands.execute.conditional.pass_count", protocol.Text{Number: new(int64(6))})

	c.ChatCommand(`summon villager 18.5 64 3.5 {NoAI:1b,NoGravity:1b,Tags:["vil"]}`)
	c.Settle()
	c.ChatCommand(`ride @e[tag=vil,limit=1] mount @e[type=item,limit=1]`)
	servertest.AwaitSystemChatSaying(t, c, "commands.ride.mount.success")
	c.ChatCommand(`ride @e[tag=vil,limit=1] dismount`)
	servertest.AwaitSystemChatSaying(t, c, "commands.ride.dismount.success")
}

// vanilla: EndCrystal.tick, Entity.rideTick, Entity.handlePortal
func TestMountedCrystalPortalCooldownRuns(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, livingSavedConfig(), "Rider", servertest.OpsListing(t, "Rider"))
	servertest.HoldTicks(t, srv)
	c.Settle()

	c.ChatCommand(`summon pig 9.5 69.25 3.5 {NoAI:1b,NoGravity:1b,Tags:["cd_pig"]}`)
	c.ChatCommand(`summon end_crystal 9.5 70 3.5 {ShowBottom:0b,PortalCooldown:100,Tags:["cd_ec"]}`)
	c.Settle()
	const pig = "@e[tag=cd_pig,limit=1]"
	const cooldown = "Passengers[0].PortalCooldown"
	c.ChatCommand(`ride @e[tag=cd_ec,limit=1] mount ` + pig)
	servertest.AwaitSystemChatSaying(t, c, "commands.ride.mount.success")
	servertest.RunTicks(t, srv, 1)
	c.Settle()
	if got := livingData(t, c, pig, cooldown); got != "99" {
		t.Errorf("PortalCooldown in air = %s, want 99", got)
	}

	// The pig's hitbox ends below the portal shape, which starts at 70 + 6/16.
	c.ChatCommand(`setblock 9 70 3 end_portal`)
	servertest.AwaitSystemChatSaying(t, c, "commands.setblock.success")
	servertest.RunTicks(t, srv, 1)
	c.Settle()
	if got := livingData(t, c, pig, cooldown); got != "98" {
		t.Errorf("PortalCooldown touching End portal = %s, want 98", got)
	}
}
