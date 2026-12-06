package combat

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/registry"
)

func awaitArrowLeavesGround(t *testing.T, srv *server.Server, c *servertest.Client, arrowID int32) bool {
	t.Helper()
	return c.ReadTicks(srv, servertest.SkeletonTicks, func(id int32, data []byte) bool {
		if id != protocol.IDPlayEntityMetadata || protocol.NewReader(data).ReadVarInt() != arrowID {
			return false
		}
		m := servertest.ReadArrowMetadata(c, data)
		return m.Seen && !m.InGround
	})
}

func TestAnArrowFallsWhenTheBlockItStuckInIsBroken(t *testing.T) {
	t.Parallel()
	srv, c, playerID := servertest.JoinAs(t, servertest.BowTestConfig(), "Archer")
	servertest.GiveBowAndArrows(srv, "Archer")

	stone, ok := registry.FindState("minecraft:stone", nil)
	if !ok {
		t.Fatal("the block registry has no stone")
	}
	for y := int32(64); y <= 66; y++ {
		if !srv.SetBlock(4, y, 0, stone) {
			t.Fatalf("could not place the wall at (4, %d, 0)", y)
		}
	}

	c.MoveTo(0.5, 64, 0.5, -90, 0)
	servertest.DrawBow(c, -90, 0)
	servertest.HoldDraw(t, srv, "Archer", 24)
	servertest.ReleaseBow(c)
	arrow := servertest.ExpectArrowSpawn(srv, c)
	stuck := c.ReadTicks(srv, servertest.SkeletonTicks, func(id int32, data []byte) bool {
		return id == protocol.IDPlayEntityMetadata &&
			protocol.NewReader(data).ReadVarInt() == arrow.EntityID &&
			servertest.ReadArrowMetadata(c, data).InGround
	})
	if !stuck {
		t.Fatal("the arrow never came to rest in the wall")
	}

	for y := int32(64); y <= 66; y++ {
		srv.SetBlock(4, y, 0, 0)
	}
	if !awaitArrowLeavesGround(t, srv, c, arrow.EntityID) {
		t.Fatal("the arrow whose block was broken never left the ground")
	}

	landed := c.ReadTicks(srv, servertest.SkeletonTicks, func(id int32, data []byte) bool {
		return id == protocol.IDPlayEntityMetadata &&
			protocol.NewReader(data).ReadVarInt() == arrow.EntityID &&
			servertest.ReadArrowMetadata(c, data).InGround
	})
	if !landed {
		t.Fatal("the freed arrow never came back to the ground")
	}
	c.MoveTo(3.4, 64, 0.5, -90, 0)
	picked, removed := false, false
	c.ReadTicks(srv, servertest.SkeletonTicks, func(gotID int32, data []byte) bool {
		switch gotID {
		case protocol.IDPlayPickupItem:
			if collected, collector, count := servertest.ReadPickupItem(c, data); collected == arrow.EntityID && collector == playerID && count == 1 {
				picked = true
			}
		case protocol.IDPlayRemoveEntities:
			r := protocol.NewReader(data)
			for range r.ReadVarInt() {
				if r.ReadVarInt() == arrow.EntityID {
					removed = true
				}
			}
		}
		return picked && removed
	})
	if !picked {
		t.Fatal("the fallen arrow could not be picked up where it landed")
	}
	if !removed {
		t.Fatal("the picked-up arrow was never taken out of the world")
	}
	if got := srv.InventorySlot("Archer", 37); got.Count != 5 {
		t.Errorf("the quiver holds %d arrows after the pickup, want the five one arrow came back to", got.Count)
	}
}
