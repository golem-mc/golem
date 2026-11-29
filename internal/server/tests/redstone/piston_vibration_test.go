package redstone

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// TestAPistonExtendingActivatesASculkSensor: the extend posts block_activate,
// frequency 10.
// vanilla: PistonBaseBlock.triggerEvent
func TestAPistonExtendingActivatesASculkSensor(t *testing.T) {
	t.Parallel()
	srv, c := comparatorSensorScene(t)
	servertest.Setblock(t, c, 1, 64, 4, "piston[facing=up]")
	servertest.HoldTicks(t, srv)
	servertest.Setblock(t, c, 1, 64, 3, "redstone_block")
	servertest.RunTicks(t, srv, 8)
	expectComparator(t, srv, "10")
}

// TestAStickyPistonRetractingActivatesASculkSensor: the contract posts
// block_deactivate, frequency 9.
// vanilla: PistonBaseBlock.triggerEvent
func TestAStickyPistonRetractingActivatesASculkSensor(t *testing.T) {
	t.Parallel()
	srv, c := comparatorSensorScene(t)
	srv.SetBlock(4, 64, 4, servertest.MustState(t, "minecraft:air", nil))
	servertest.Setblock(t, c, 1, 64, 4, "sticky_piston[facing=up]")
	servertest.Setblock(t, c, 1, 64, 3, "redstone_block")
	servertest.RunTicks(t, srv, 20)
	srv.SetBlock(4, 64, 4, servertest.MustState(t, "minecraft:sculk_sensor", nil))
	servertest.RunTicks(t, srv, 8)
	servertest.Setblock(t, c, 1, 64, 3, "air")
	servertest.RunTicks(t, srv, 8)
	expectComparator(t, srv, "9")
}
