package redstone

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: DiodeBlock.checkTickOnNeighbor, RedstoneLampBlock.neighborChanged, LevelTicks.collectTicks
func TestLampReschedulesWhileItsTickIsDue(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	servertest.HoldTicks(t, srv)

	servertest.Setblock(t, c, 6, 64, 5, "stone")
	servertest.Setblock(t, c, 5, 65, 5, "redstone_lamp")
	servertest.Setblock(t, c, 6, 65, 5, "repeater[facing=east,delay=1]")
	expect := func(powered, lit string) {
		t.Helper()
		servertest.ExpectBlockNamed(t, srv, 6, 65, 5, "minecraft:repeater", map[string]string{"powered": powered})
		servertest.ExpectBlockNamed(t, srv, 5, 65, 5, "minecraft:redstone_lamp", map[string]string{"lit": lit})
	}
	drive := func(state string) {
		servertest.Setblock(t, c, 7, 65, 5, state)
		servertest.RunTicks(t, srv, 2)
	}

	drive("redstone_block")
	expect("true", "true")
	drive("air") // T-4: book the lamp's first turn-off.
	expect("false", "true")
	drive("redstone_block") // T-2
	expect("true", "true")
	drive("air") // T: the repeater cuts power before the due lamp tick runs.
	expect("false", "false")
	drive("redstone_block") // T+2
	expect("true", "true")
	drive("air") // T+4: the turn-off booked at T runs after the repeater.
	expect("false", "false")
}
