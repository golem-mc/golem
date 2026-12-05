package movement

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func TestSandFallsWhenItsSupportIsBroken(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Builder")

	const x, z = int32(5), int32(0)
	stoneItem, _ := registry.ItemID("minecraft:stone")
	sandItem, _ := registry.ItemID("minecraft:sand")
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: stoneItem, Count: 1})
	c.PlaceBlock(x, 63, z, protocol.FaceTop)
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: sandItem, Count: 1})
	c.PlaceBlock(x, 64, z, protocol.FaceTop)

	sand := waitForBlock(t, srv, x, 65, z, func(s uint16) bool { return s != 0 })

	c.BreakBlock(x, 64, z)
	waitForBlock(t, srv, x, 64, z, func(s uint16) bool { return s == sand })
	if got := srv.BlockAt(x, 65, z); got != 0 {
		t.Errorf("block the sand fell from = %d, want 0 (air)", got)
	}
}

func waitForBlock(t *testing.T, srv *server.Server, x, y, z int32, ok func(uint16) bool) uint16 {
	t.Helper()
	servertest.UntilTicks(t, srv, 100, fmt.Sprintf("block at (%d, %d, %d)", x, y, z),
		func() bool { return ok(srv.BlockAt(x, y, z)) })
	return srv.BlockAt(x, y, z)
}
