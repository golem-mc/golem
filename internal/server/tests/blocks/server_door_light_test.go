package blocks

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func TestAClosedDoorPassesLightIntoTheRoomBehindIt(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	c := connect().Join("Builder")
	edge := servertest.JoinAtViewEdge(t, srv, connect, "Edge")
	srv.StopTick()

	stone, _ := registry.FindState("minecraft:stone", nil)

	for x := int32(1); x <= 7; x++ {
		for z := int32(1); z <= 7; z++ {
			if x != 1 && x != 7 && z != 1 && z != 7 {
				continue // the hollow interior
			}
			for y := int32(64); y <= 66; y++ {
				if x == 1 && z == 4 && (y == 64 || y == 65) {
					continue // the doorway
				}
				srv.SetBlock(x, y, z, stone)
			}
		}
	}
	for x := int32(1); x <= 7; x++ {
		for z := int32(1); z <= 7; z++ {
			srv.SetBlock(x, 67, z, stone)
		}
	}
	srv.RelightAt(4, 4)

	openSky := srv.SkyLightAt(2, 64, 4)
	if openSky == 0 {
		t.Fatalf("an open doorway leaves no sky light behind it")
	}

	srv.SetBlock(1, 64, 4, stone)
	srv.SetBlock(1, 65, 4, stone)
	srv.RelightAt(4, 4)
	if sky, block := srv.SkyLightAt(2, 64, 4), srv.BlockLightAt(2, 64, 4); sky != 0 || block != 0 {
		t.Fatalf("a walled-up room still has light behind the wall: sky %d, block %d, want 0 and 0", sky, block)
	}

	srv.SetBlock(1, 64, 4, 0)
	srv.SetBlock(1, 65, 4, 0)
	srv.RelightAt(4, 4)
	door, ok := registry.ItemID("minecraft:oak_door")
	if !ok {
		t.Fatal("no minecraft:oak_door item")
	}
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: door, Count: 1})
	c.Settle()
	c.UseBlock(1, 63, 4)
	c.Settle()
	if _, props := doorAt(t, srv, 1, 64, 4); props["open"] != "false" {
		t.Fatalf("the placed door is not standing shut: %v", props)
	}
	if closedSky := srv.SkyLightAt(2, 64, 4); closedSky != openSky {
		t.Errorf("the closed door passes sky light %d to the cell behind it, want the open doorway's %d", closedSky, openSky)
	}

	torch, ok := registry.ItemID("minecraft:torch")
	if !ok {
		t.Fatal("no minecraft:torch item")
	}
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: torch, Count: 1})
	c.Settle()
	c.UseBlock(0, 63, 4)
	sent := readLightUpdate(t, srv, edge, 0, 0)
	_, sentDoorBlock := servertest.ReadLightUpdate(t, sent).At(1, 64, 4)
	sentSky, sentBlock := servertest.ReadLightUpdate(t, sent).At(2, 64, 4)
	if sentSky != 0 {
		t.Errorf("the server sends sky light %d for a torch's relight, want none", sentSky)
	}
	if sentDoorBlock == 0 {
		t.Errorf("the server sends no block light for the closed door's own cell")
	}
	if sentBlock == 0 {
		t.Errorf("the server sends no block light for the cell behind the closed door")
	}
	if sentBlock != srv.BlockLightAt(2, 64, 4) {
		t.Errorf("the sent block light %d disagrees with the world's %d", sentBlock, srv.BlockLightAt(2, 64, 4))
	}

	wantSky, wantBlock := srv.SkyLightAt(2, 64, 4), srv.BlockLightAt(2, 64, 4)
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{})
	c.Settle()
	c.UseBlock(1, 64, 4)
	c.Settle()
	if _, props := doorAt(t, srv, 1, 64, 4); props["open"] != "true" {
		t.Fatalf("the door did not open: %v", props)
	}
	if sky, block := srv.SkyLightAt(2, 64, 4), srv.BlockLightAt(2, 64, 4); sky != wantSky || block != wantBlock {
		t.Errorf("opening the door changed the light behind it: sky %d, block %d, want %d and %d", sky, block, wantSky, wantBlock)
	}
}

func doorAt(t *testing.T, srv *server.Server, x, y, z int32) (string, map[string]string) {
	t.Helper()
	name, props, ok := registry.BlockStateName(srv.BlockAt(x, y, z))
	if !ok || name != "minecraft:oak_door" {
		t.Fatalf("the block at (%d, %d, %d) is %s, want a minecraft:oak_door", x, y, z, name)
	}
	return name, registry.ParseStateProps(props)
}

func readLightUpdate(t *testing.T, srv *server.Server, w *servertest.Client, cx, cz int32) []byte {
	t.Helper()
	var found []byte
	w.ReadTicks(srv, 1200, func(id int32, data []byte) bool {
		if id != protocol.IDPlayUpdateLight {
			return false
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() == cx && r.ReadVarInt() == cz {
			found = data
		}
		return found != nil
	})
	if found == nil {
		t.Fatalf("no update light for chunk (%d, %d) arrived within %d ticks", cx, cz, 1200)
	}
	return found
}
