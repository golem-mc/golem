package blocks

import (
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestFallingScaffoldingDropsWhereItCannotStand(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Builder", servertest.OpsListing(t, "Builder"))
	servertest.HoldTicks(t, srv)
	srv.RunRconLine("setblock 4 100 3 end_rod")
	srv.RunRconLine("setblock 4 103 3 scaffolding")
	servertest.RunTicks(t, srv, 60)
	if got := srv.RunRconLine("execute if entity @e[type=item,nbt={Item:{id:\"minecraft:scaffolding\"}},x=4,y=100,z=3,distance=..40]"); len(got) != 1 || strings.Contains(got[0].Plain(), "Test failed") {
		t.Error("no scaffolding item lies at the end rod")
	}
	if got := srv.RunRconLine("execute if entity @e[type=falling_block,x=4,y=100,z=3,distance=..40]"); len(got) != 1 || !strings.Contains(got[0].Plain(), "Test failed") {
		t.Error("a falling block is still there")
	}
}
