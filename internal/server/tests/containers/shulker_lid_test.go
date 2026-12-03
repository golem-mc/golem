package containers

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// vanilla: ShulkerBoxBlock.canOpen, CollisionGetter.noCollision
func TestShulkerBoxLidBlockedByBoat(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())
	servertest.HoldTicks(t, srv)

	srv.RunLine("setblock 0 79 -3 stone")
	srv.RunLine("setblock 0 80 0 purple_shulker_box[facing=up]")
	srv.RunLine("tp Testificate 0.5 80 -2.5 0 24")
	servertest.ExpectTeleport(t, w.Client)
	srv.RunLine("summon oak_boat 0.5 81 0.5 {Tags:[lid_blocker]}")
	if !servertest.ASpawnOfWithinTicks(w.Client, srv, 3, protocol.EntityTypeOakBoat) {
		t.Fatal("the boat above the box did not spawn")
	}

	click := func() { w.PlaceBlockAtCursor(0, 80, 0, protocol.FaceNorth, 0.5, 0.5, 0) }
	click()
	w.ReadTicks(srv, 3, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayOpenScreen:
			t.Error("clicking beneath the boat opened a screen")
		case protocol.IDPlaySoundEffect:
			if protocol.NewReader(data).ReadVarInt() == int32(registry.SoundBlockShulkerBoxOpen) {
				t.Error("clicking beneath the boat played the opening sound")
			}
		}
		return false
	})
	if t.Failed() {
		return
	}

	expectOpen := func() {
		t.Helper()
		r := protocol.NewReader(w.ExpectWithinTicks(srv, 3, protocol.IDPlayOpenScreen))
		w.Window = r.ReadVarInt()
		if got := r.ReadVarInt(); got != protocol.MenuShulkerBox {
			t.Fatalf("menu = %d, want the shulker box menu", got)
		}
	}
	srv.RunLine("kill @e[tag=lid_blocker]")
	click()
	expectOpen()

	// Give the lid progress so the closing phase outlasts the next click.
	w.Settle()
	servertest.RunTicks(t, srv, 2)
	w.CloseWindow()
	w.Settle()
	srv.RunLine("setblock 0 81 0 stone")
	click()
	expectOpen()
}
