package movement

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

func TestALadderClimbsAWallAtHeadHeight(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())

	watcher := connect().Join("Watcher")

	actor := connect().Join("Actor")

	entityID := watcher.ExpectPlayerAdded("Actor")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

	servertest.LadderScenario(t, srv, actor, watcher, entityID, 4, 64, 5)

	ladder, _ := registry.ItemID("minecraft:ladder")
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: ladder, Count: 1})
	watcher.ExpectEquipment(entityID)

	actor.MoveToGround(4.5, 64, 6.5, true)
	actor.FacePlayer(4.5, 64, 6.5, 180, 0)
	actor.Settle()

	actor.PlaceBlockAt(4, 65, 5, protocol.FaceSouth, 0.62)

	want := servertest.LadderState(t, "south")
	if seq := actor.ExpectBlockAck(); seq != 1 {
		t.Errorf("ladder ack sequence = %d, want 1", seq)
	}
	watcher.ExpectPlaceSound(t, rules.BlockPlaceSound(registry.BlockLadder).Name(), 4, 65, 6)
	got := watcher.ExpectBlockUpdate()
	if got.X != 4 || got.Y != 65 || got.Z != 6 {
		t.Errorf("ladder update at (%d,%d,%d), want (4,65,6)", got.X, got.Y, got.Z)
	}
	if got.State != want {
		t.Errorf("ladder state = %d, want %d (facing south)", got.State, want)
	}
	if world := srv.BlockAt(4, 65, 6); world != want {
		t.Errorf("world ladder = %d, want %d", world, want)
	}

	if echoes := actor.ExpectUseEchoes(4, 65, 5, protocol.FaceSouth); echoes[0] != 1 || echoes[1] != want {
		t.Errorf("tail echoes = %v, want the stone (%d) and the ladder (%d)",
			echoes, 1, want)
	}

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(entityID, "Actor")
}

func TestALadderPopsWhenItsWallGoes(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())

	watcher := connect().Join("Watcher")

	actor := connect().Join("Actor")

	entityID := watcher.ExpectPlayerAdded("Actor")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

	servertest.LadderScenario(t, srv, actor, watcher, entityID, 4, 64, 5)

	ladder, _ := registry.ItemID("minecraft:ladder")
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: ladder, Count: 1})
	watcher.ExpectEquipment(entityID)

	actor.MoveToGround(4.5, 64, 6.5, true)
	actor.FacePlayer(4.5, 64, 6.5, 180, 0)
	actor.Settle()

	servertest.RunTicks(t, srv, 4)
	actor.PlaceBlockAt(4, 65, 5, protocol.FaceSouth, 0.62)
	want := servertest.LadderState(t, "south")
	actor.ExpectBlockAck()
	got := watcher.ExpectBlockUpdate()
	if got.X != 4 || got.Y != 65 || got.Z != 6 || got.State != want {
		t.Fatalf("ladder update = (%d,%d,%d) state %d, want (4,65,6) facing south",
			got.X, got.Y, got.Z, got.State)
	}
	actor.ExpectUseEchoes(4, 65, 5, protocol.FaceSouth)

	swing := protocol.NewReader(watcher.ExpectPlay(protocol.IDPlaySwingAnimation))
	if got := swing.ReadVarInt(); got != entityID {
		t.Errorf("placement swing entity = %d, want %d", got, entityID)
	}
	if got := swing.ReadVarInt(); got != protocol.HandMain {
		t.Errorf("placement swing hand = %d, want main hand", got)
	}
	if err := swing.Err(); err != nil {
		t.Fatalf("placement swing: %v", err)
	}

	actor.BreakBlock(4, 65, 5)

	watcher.ExpectDroppedItem()
	got = watcher.ExpectBlockUpdate()
	if got.X != 4 || got.Y != 65 || got.Z != 5 || got.State != 0 {
		t.Errorf("break update = (%d,%d,%d) state %d, want (4,65,5) air",
			got.X, got.Y, got.Z, got.State)
	}
	got = watcher.ExpectBlockUpdate()
	if got.X != 4 || got.Y != 65 || got.Z != 6 || got.State != 0 {
		t.Errorf("pop update = (%d,%d,%d) state %d, want (4,65,6) air",
			got.X, got.Y, got.Z, got.State)
	}
	if seq := actor.ExpectBlockAck(); seq != 1 {
		t.Errorf("break ack sequence = %d, want 1", seq)
	}
	if a, b := srv.BlockAt(4, 65, 5), srv.BlockAt(4, 65, 6); a != 0 || b != 0 {
		t.Errorf("world after the pop: wall %d ladder %d, want both air", a, b)
	}

	drop := actor.ExpectDroppedItem()
	if id, _ := registry.ItemID("minecraft:ladder"); drop.Stack.ItemID != id {
		t.Errorf("dropped item = %d, want the ladder (%d)", drop.Stack.ItemID, id)
	}

	watcher.ExpectPickup(drop.EntityID, entityID)
	entries := watcher.ExpectEquipment(entityID)
	if main := servertest.EquipEntry(entries, 0); main.ItemID != ladder || main.Count != 2 {
		t.Errorf("held stack after the pickup = %d x%d, want the ladder (%d) x2",
			main.ItemID, main.Count, ladder)
	}

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(entityID, "Actor")
}
