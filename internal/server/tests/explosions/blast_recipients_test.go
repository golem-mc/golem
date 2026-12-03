package explosions

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// vanilla: ServerLevel.explode
func TestExplosionPacketExcludesThe64BlockBoundary(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Watcher")
	servertest.HoldTicks(t, srv)
	pos := srv.PlayerPosition("Watcher")

	srv.BlastAt(pos.X+63.999, pos.Y, pos.Z, 4)
	boom := servertest.ReadExplosion(c, c.ExpectWithinTicks(srv, 1, protocol.IDPlayExplosion))
	if boom.X != pos.X+63.999 || boom.Y != pos.Y || boom.Z != pos.Z {
		t.Fatalf("explosion center = (%v, %v, %v), want (%v, %v, %v)",
			boom.X, boom.Y, boom.Z, pos.X+63.999, pos.Y, pos.Z)
	}

	srv.BlastAt(pos.X+64, pos.Y, pos.Z, 4)
	c.ExpectNoneWithinTicks(srv, 1, servertest.PacketIs(protocol.IDPlayExplosion))
}

// vanilla: ServerExplosion.getSeenPercent, AABB.clipPoint
func TestBlastAtAStoneCornerKeepsFullPlayerKnockback(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
	servertest.HoldTicks(t, srv)
	c.ChatCommand("tp @s 2.25 65.5 0.5")
	c.ExpectWithinTicks(srv, 1, protocol.IDPlaySyncPosition)

	push := func() [3]float64 {
		srv.BlastAt(1, 65, 1, 2)
		boom := servertest.ReadExplosion(c, c.ExpectWithinTicks(srv, 1, protocol.IDPlayExplosion))
		if !boom.Pushed {
			t.Fatal("explosion packet has no player knockback")
		}
		return [3]float64{boom.KX, boom.KY, boom.KZ}
	}
	clearPush := push()
	if clearPush[0] <= 0 {
		t.Fatalf("unobstructed blast push = %v, want push away from blast", clearPush)
	}

	// Every ray meets this stone at the blast centre's corner.
	if !srv.SetBlock(0, 64, 0, registry.BlockStone.DefaultState()) {
		t.Fatal("failed to place stone")
	}
	if got := push(); got != clearPush {
		t.Errorf("blast touching the stone's corner pushes %v, want unobstructed push %v", got, clearPush)
	}
}
