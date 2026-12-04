package survival

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestPowderSnowLandingHurtsNothingAndPlaysBigFall(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, c, _ := servertest.JoinAs(t, cfg, "Faller", servertest.OpsListing(t, "Faller"))
	servertest.HoldTicks(t, srv)
	c.ChatCommand("setblock 0 64 0 powder_snow")
	servertest.AwaitTicks(t, srv, 2)

	c.MoveToGround(0.5, 74.9, 0.5, false)
	c.MoveToGround(0.5, 69.9, 0.5, false)
	c.MoveToGround(0.5, 64.9, 0.5, true)

	servertest.ExpectSoundEvent(t, c, "minecraft:entity.player.big_fall")
	c.ExpectNoneWithinTicks(srv, 0, servertest.PacketIs(protocol.IDPlayDamageEvent, protocol.IDPlaySetHealth))
}
