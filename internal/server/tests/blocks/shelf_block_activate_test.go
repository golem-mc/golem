package blocks

import (
	"sync/atomic"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestHoppersAndDataPostBlockActivateAtAShelf(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	var pushed, pulled, edited atomic.Int32
	srv.ObserveGameEvents(func(event string, x, y, z float64) {
		if event != "minecraft:block_activate" || (y != 64.5 && y != 65.5) {
			return
		}
		switch x {
		case 5.5:
			pushed.Add(1)
		case 9.5:
			pulled.Add(1)
		case 13.5:
			edited.Add(1)
		}
	})
	servertest.HoldTicks(t, srv)
	servertest.Setblock(t, c, 5, 64, 4, "oak_shelf[facing=north]")
	servertest.Setblock(t, c, 5, 65, 4, `hopper[facing=down]{Items:[{Slot:0,id:"minecraft:stone",count:3}]}`)
	servertest.Setblock(t, c, 9, 65, 4, "oak_shelf[facing=north]{Items:[{Slot:0,id:\"minecraft:dirt\",count:3}]}")
	servertest.Setblock(t, c, 9, 64, 4, "hopper[facing=down]")
	servertest.Setblock(t, c, 13, 64, 4, "oak_shelf[facing=north]")
	c.ChatCommand(`data merge block 13 64 4 {Items:[{Slot:1,id:"minecraft:dirt",count:1}]}`)
	c.Settle()
	servertest.RunTicks(t, srv, 40)
	if got := pushed.Load() + pulled.Load(); got != 6 {
		t.Errorf("hoppers posted %d block_activate events at the shelves (push %d, pull %d), want 6", got, pushed.Load(), pulled.Load())
	}
	if edited.Load() != 1 {
		t.Errorf("/data merge block posted %d block_activate events, want 1", edited.Load())
	}
}
