package redstone

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestPistonCannotExtendAcrossTheWorldBorder(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Actor", servertest.OpsListing(t, "Actor"))

	c.ChatCommand("worldborder set 10")
	c.ExpectPlay(protocol.IDPlaySetBorderSize)
	servertest.Setblock(t, c, 4, 64, 0, "piston[facing=east]")
	servertest.Setblock(t, c, 3, 64, 0, "redstone_block")
	servertest.RunTicks(t, srv, 3)

	servertest.ExpectBlockNamed(t, srv, 4, 64, 0, "minecraft:piston", map[string]string{"facing": "east", "extended": "false"})
}
