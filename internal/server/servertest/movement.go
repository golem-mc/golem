package servertest

import (
	"bytes"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func StartFallFlying(c *Client) {
	c.T.Helper()
	c.Send(protocol.IDPlayPlayerCommand, func(b *protocol.Buffer) {
		b.PutVarInt(c.PlayerEntityID) // the ignored self-naming
		b.PutVarInt(protocol.PlayerCommandStartFlyingElytra)
		b.PutVarInt(0) // no horse jump
	})
}

func AwaitSystemChatSaying(t *testing.T, c *Client, key string) {
	t.Helper()
	var skipped []PushedPacket
	defer func() { c.Unread(skipped...) }()
	for packetID, data := range c.Packets(10 * time.Second) {
		if packetID == protocol.IDPlaySystemChat && bytes.Contains(data, []byte(key)) {
			return
		}
		skipped = append(skipped, PushedPacket{Id: packetID, Data: data})
	}
	t.Fatalf("no system chat saying %s arrived", key)
}

func StartExecuteWorldForTwo(t *testing.T, runner, guest string) (*server.Server, *Client, *Client, int32) {
	t.Helper()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, connect := Start(t, cfg, OpsListing(t, runner))
	r := connect().Join(runner)
	g := connect().Join(guest)
	guestID := g.PlayerEntityID
	r.ExpectPlayerAdded(guest)
	r.Settle()
	return srv, r, g, guestID
}

func ChargeByHand(t *testing.T, srv *server.Server, name string, ticks int32) {
	t.Helper()
	for i := int32(0); srv.AttackTicks(name) < ticks; i++ {
		if i == 2*ticks {
			t.Fatalf("%d hand ticks left %s's swing at %d", i, name, srv.AttackTicks(name))
		}
		srv.TickSurvival()
	}
}

func (c *Client) Stab() {
	c.T.Helper()
	c.Send(protocol.IDPlayPlayerAction, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.PlayerActionStab)
		b.PutPosition(0, 0, 0)
		b.PutI8(0)     // face
		b.PutVarInt(0) // sequence
	})
}

func LadderScenario(t *testing.T, srv *server.Server, actor, watcher *Client, entityID int32, x, y, z int32) {
	t.Helper()
	stone, _ := registry.ItemID("minecraft:stone")
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: stone, Count: 1})
	if watcher != nil {
		watcher.ExpectEquipment(entityID)
	}

	actor.PlaceBlock(x, y, z, protocol.FaceTop)
	if watcher != nil {
		if got := watcher.ExpectBlockUpdate(); got.X != x || got.Y != y || got.Z != z || got.State != 1 {
			t.Fatalf("wall stone update = (%d,%d,%d) state %d, want (%d,%d,%d) stone",
				got.X, got.Y, got.Z, got.State, x, y, z)
		}
	}
	if seq := actor.ExpectBlockAck(); seq != 1 {
		t.Fatalf("wall stone ack sequence = %d, want 1", seq)
	}
	if echoes := actor.ExpectUseEchoes(x, y, z, protocol.FaceTop); echoes[0] != 1 || echoes[1] != 0 {
		t.Fatalf("wall stone echoes = %v, want the stone (%d) and the air (%d)", echoes, 1, 0)
	}

	actor.PlaceBlock(x, y+1, z, protocol.FaceTop)
	if watcher != nil {
		if got := watcher.ExpectBlockUpdate(); got.X != x || got.Y != y+1 || got.Z != z || got.State != 1 {
			t.Fatalf("wall stone update = (%d,%d,%d) state %d, want (%d,%d,%d) stone",
				got.X, got.Y, got.Z, got.State, x, y+1, z)
		}
	}
	actor.ExpectBlockAck()
	if echoes := actor.ExpectUseEchoes(x, y+1, z, protocol.FaceTop); echoes[0] != 1 || echoes[1] != 0 {
		t.Fatalf("wall stone echoes = %v, want the stone (%d) and the air (%d)", echoes, 1, 0)
	}

	if got := srv.BlockAt(x, y, z); got != 1 {
		t.Fatalf("wall stone = %d, want 1", got)
	}
}

func MetadataPose(t *testing.T, data []byte) (int32, bool) {
	t.Helper()
	r := protocol.NewReader(data)
	r.ReadVarInt() // entity ID
	m, ok := ReadMetadata(r)
	if !ok {
		t.Fatal("entity metadata did not decode")
	}
	m.Only(t, protocol.MetadataIndexEntityFlags, protocol.MetadataIndexSkinParts, protocol.MetadataIndexHandState,
		protocol.MetadataIndexAir, protocol.MetadataIndexMainHand, protocol.MetadataIndexPose)
	e := MetaOf(m, protocol.MetadataIndexPose)
	if e == nil {
		return 0, false
	}
	return e.VarintVal, true
}

func SoleItemY(t *testing.T, srv *server.Server) float64 {
	t.Helper()
	items := srv.ItemsInDimension(world.DimensionName)
	if len(items) != 1 {
		t.Fatalf("items standing in the overworld = %d, want the one under test", len(items))
	}
	return items[0].Y
}

func SoleTNTY(t *testing.T, srv *server.Server) float64 {
	t.Helper()
	tnts := srv.TNTsInDimension(world.DimensionName)
	if len(tnts) != 1 {
		t.Fatalf("primed TNT burning in the overworld = %d, want the one under test", len(tnts))
	}
	return tnts[0].Y
}
