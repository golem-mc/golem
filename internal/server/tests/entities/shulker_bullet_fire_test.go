package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// TestBurningShulkerBulletIsDestroyedByFireDamage: a bullet whose fire counter
// stands on a multiple of 20 takes the periodic fire damage in its base tick,
// and any damage destroys it.
// vanilla: Entity.baseTick, ShulkerBullet.hurtServer
func TestBurningShulkerBulletIsDestroyedByFireDamage(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Tester", servertest.OpsListing(t, "Tester"))
	servertest.HoldTicks(t, srv)
	c.ChatCommand("summon shulker_bullet 4.5 64 4.5 {NoGravity:1b,Fire:40s}")
	c.Settle()
	c.ChatCommand("data get entity @e[type=shulker_bullet,distance=..8,x=4.5,y=64,z=4.5,limit=1] Fire")
	if line := servertest.FeedbackComponent(t, c); line.Translate != "commands.data.entity.query" {
		t.Fatalf("burning bullet missing before the step: %+v", line)
	}
	servertest.RunTicks(t, srv, 1)
	c.ChatCommand("data get entity @e[type=shulker_bullet,distance=..8,x=4.5,y=64,z=4.5,limit=1] Pos")
	if line := servertest.FeedbackComponent(t, c); line.Translate == "commands.data.entity.query" {
		t.Errorf("burning shulker bullet survived: %+v", line)
	}
}
