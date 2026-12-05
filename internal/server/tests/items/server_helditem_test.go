package items

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
)

func TestAHotbarSwapDropsTheMeal(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BowTestConfig(), "Eater")
	srv.SetFood("Eater", 10)

	bread := servertest.MustItem("minecraft:bread")
	srv.GiveSlot("Eater", player.HotbarSlot, protocol.ItemStack{ItemID: bread, Count: 1})
	srv.GiveSlot("Eater", player.HotbarSlot+1, protocol.ItemStack{ItemID: bread, Count: 1})

	servertest.HoldTicks(t, srv)
	c.UseItemRightClicks(protocol.HandMain)
	c.Settle()
	if !srv.Eating("Eater") {
		t.Fatal("the meal begins with the Use Item packet")
	}

	c.SwapHotbarSlot(1)
	c.Settle()
	if srv.Eating("Eater") {
		t.Error("the meal is still in progress after the swap to another slot")
	}

	servertest.RunTicks(t, srv, 40)
	c.DrainSurvivalTraffic()
	for _, slot := range []int{player.HotbarSlot, player.HotbarSlot + 1} {
		if got := srv.InventorySlot("Eater", slot); got.ItemID != bread || got.Count != 1 {
			t.Errorf("the bread in slot %d after the swap = %+v, want it still whole", slot, got)
		}
	}
}

func TestAHotbarSwapLowersTheShield(t *testing.T) {
	t.Parallel()
	srv, c, blockerID := servertest.JoinAs(t, servertest.BowTestConfig(), "Blocker")

	shield := servertest.MustItem("minecraft:shield")
	srv.GiveSlot("Blocker", player.HotbarSlot, protocol.ItemStack{ItemID: shield, Count: 1})
	srv.GiveSlot("Blocker", player.HotbarSlot+1, protocol.ItemStack{ItemID: shield, Count: 1})

	c.UseItemRightClicks(protocol.HandMain)
	c.ExpectHandState(blockerID, protocol.EntityFlagHandActive)

	c.SwapHotbarSlot(1)
	c.ExpectHandState(blockerID, 0)
}
