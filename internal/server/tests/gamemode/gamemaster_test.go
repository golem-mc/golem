package gamemode

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func expectNothingPlaced(t *testing.T, c *servertest.Client, x, y, z int32) {
	t.Helper()
	var updates []servertest.BlockChange
	var sounds int
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayBlockUpdate:
			r := protocol.NewReader(data)
			ux, uy, uz := r.ReadPosition()
			updates = append(updates, servertest.BlockChange{X: ux, Y: uy, Z: uz})
		case protocol.IDPlaySoundEffect:
			if !servertest.IsPlayerMovementSound(data) {
				sounds++
			}
		}
	})
	for _, u := range updates {
		if u.X == x && u.Y == y && u.Z == z {
			t.Errorf("a block update for a refused placement arrived at (%d,%d,%d)", x, y, z)
		}
	}
	if sounds > 0 {
		t.Errorf("a refused placement played %d sound effect(s)", sounds)
	}
}

func TestACreativeOperatorLaysAGameMasterBlock(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig(), servertest.OpsListing(t, "Actor"))

	watcher := connect().Join("Watcher")

	actor := connect().Join("Actor")

	entityID := watcher.ExpectPlayerAdded("Actor")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

	commandBlock, _ := registry.ItemID("minecraft:command_block")
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: commandBlock, Count: 1})
	watcher.ExpectEquipment(entityID)

	servertest.PrepareGameMasterPlacement(actor)

	actor.PlaceBlockAt(4, 63, 5, protocol.FaceTop, 0.5)
	if seq := actor.ExpectBlockAck(); seq != 1 {
		t.Errorf("creative operator ack sequence = %d, want 1", seq)
	}
	actor.ExpectUseEchoes(4, 63, 5, protocol.FaceTop)

	watcher.ExpectPlaceSound(t, rules.BlockPlaceSound(registry.BlockCommandBlock).Name(), 4, 64, 5)
	if got := watcher.ExpectBlockUpdate(); got.X != 4 || got.Y != 64 || got.Z != 5 {
		t.Errorf("command block update at (%d,%d,%d), want (4,64,5)", got.X, got.Y, got.Z)
	}
	servertest.ExpectBlockNamed(t, srv, 4, 64, 5, "minecraft:command_block", nil)

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(entityID, "Actor")
}

func TestANonOperatorCannotLayAGameMasterBlock(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Guest")

	commandBlock, _ := registry.ItemID("minecraft:command_block")
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: commandBlock, Count: 1})

	servertest.PrepareGameMasterPlacement(c)

	c.PlaceBlockAt(4, 63, 5, protocol.FaceTop, 0.5)
	if seq := c.ExpectBlockAck(); seq != 1 {
		t.Errorf("non-operator ack sequence = %d, want 1", seq)
	}
	if echoes := c.ExpectUseEchoes(4, 63, 5, protocol.FaceTop); echoes[0] != 1 || echoes[1] != 0 {
		t.Errorf("refusal echoes = %v, want the stone (%d) and the air (%d)", echoes, 1, 0)
	}
	if got := srv.BlockAt(4, 64, 5); got != 0 {
		t.Errorf("world after a non-operator's placement = %d, want 0 (air)", got)
	}
}

func TestACreativeOperatorBreaksAGameMasterBlock(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig(), servertest.OpsListing(t, "Actor"))

	watcher := connect().Join("Watcher")

	actor := connect().Join("Actor")

	entityID := watcher.ExpectPlayerAdded("Actor")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

	state, ok := registry.FindState("minecraft:command_block", nil)
	if !ok {
		t.Fatal("no command block state")
	}
	if !srv.SetBlock(servertest.DigTarget[0], servertest.DigTarget[1], servertest.DigTarget[2], state) {
		t.Fatal("could not stand the command block")
	}
	actor.MoveToGround(0.5, 64, 0.5, true)
	actor.Settle()
	watcher.Settle()

	actor.StartDigging(servertest.DigTarget[0], servertest.DigTarget[1], servertest.DigTarget[2])

	if got := watcher.ExpectBlockUpdate(); got.X != servertest.DigTarget[0] || got.Y != servertest.DigTarget[1] ||
		got.Z != servertest.DigTarget[2] || got.State != 0 {
		t.Errorf("operator's break told the watcher (%d,%d,%d) state %d, want (%d,%d,%d) air",
			got.X, got.Y, got.Z, got.State, servertest.DigTarget[0], servertest.DigTarget[1], servertest.DigTarget[2])
	}
	if seq := actor.ExpectBlockAck(); seq != 1 {
		t.Errorf("operator's break acknowledged as sequence %d, want 1", seq)
	}
	servertest.ExpectBlockNamed(t, srv, servertest.DigTarget[0], servertest.DigTarget[1], servertest.DigTarget[2], "minecraft:air", nil)

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(entityID, "Actor")
}
