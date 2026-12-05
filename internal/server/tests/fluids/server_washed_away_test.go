package fluids

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func washAway(t *testing.T, ground, block, drop string) {
	t.Helper()
	washAwayBy(t, "water", 10, ground, block, drop)
}

func washAwayBy(t *testing.T, fluid string, ticks int, ground, block, drop string) {
	t.Helper()
	srv, c := servertest.AttachActor(t)
	srv.StopTick()
	if ground != "" {
		servertest.Setblock(t, c, 7, 63, 3, ground)
	}
	servertest.Setblock(t, c, 7, 64, 3, block)
	c.Settle()
	servertest.ExpectNoDroppedItems(t, srv)

	servertest.Setblock(t, c, 6, 64, 3, fluid)
	c.Settle()
	srv.TickPhysics(ticks)
	fizzed := false
	c.SettleAndCollect(func(id int32, data []byte) {
		if id != protocol.IDPlayWorldEvent {
			return
		}
		if ev, x, y, z, _ := servertest.ReadWorldEvent(t, data); ev == 1501 && x == 7 && y == 64 && z == 3 {
			fizzed = true
		}
	})

	if name, _ := servertest.StateProps(srv.BlockAt(7, 64, 3)); name != "minecraft:"+fluid {
		t.Fatalf("the %s cell holds %s, want the %s that washed it away", block, name, fluid)
	}
	if drop != "" {
		servertest.ExpectOneDroppedItem(t, srv, drop)
		return
	}
	servertest.ExpectNoDroppedItems(t, srv)
	if !fizzed {
		t.Fatalf("the client was sent no lava fizz at the %s cell", block)
	}
}

func TestWaterWashesAwayCobweb(t *testing.T) {
	t.Parallel()
	washAway(t, "", "cobweb", "minecraft:string")
}
