package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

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
