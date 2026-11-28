package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// TestLightningDestroysShulkerBullet: a bolt's strike hurts a shulker bullet,
// which any damage destroys.
// vanilla: LightningBolt.tick, ShulkerBullet.hurtServer
func TestLightningDestroysShulkerBullet(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Tester", servertest.OpsListing(t, "Tester"))
	servertest.HoldTicks(t, srv)
	c.ChatCommand("summon shulker_bullet 4.5 64 4.5 {NoGravity:1b}")
	c.ChatCommand("summon shulker_bullet 40.5 64 40.5 {NoGravity:1b}")
	c.ChatCommand("tag @e[type=shulker_bullet,distance=..8,x=4.5,y=64,z=4.5] add near")
	c.ChatCommand("tag @e[type=shulker_bullet,distance=..8,x=40.5,y=64,z=40.5] add far")
	c.Settle()
	c.ChatCommand("summon lightning_bolt 4.5 64 4.5")
	c.Settle()
	servertest.RunTicks(t, srv, 2)
	c.ChatCommand("data get entity @e[tag=near,limit=1] Pos")
	if line := servertest.FeedbackComponent(t, c); line.Translate == "commands.data.entity.query" {
		t.Errorf("struck shulker bullet survived: %+v", line)
	}
	c.ChatCommand("data get entity @e[tag=far,limit=1] Pos")
	if line := servertest.FeedbackComponent(t, c); line.Translate != "commands.data.entity.query" {
		t.Errorf("distant shulker bullet gone: %+v", line)
	}
}
