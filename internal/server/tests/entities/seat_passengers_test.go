package entities

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: ServerEntity.sendChanges, ClientboundSetPassengersPacket
func TestFixtureSeatPassengerLists(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Rider", servertest.OpsListing(t, "Rider"))
	servertest.HoldTicks(t, srv)
	c.Settle()

	spawned := map[int32]int32{}
	passengers := map[int32][]int32{}
	collect := func(id int32, data []byte) {
		switch id {
		case protocol.IDPlaySpawnEntity:
			r := protocol.NewReader(data)
			body := r.ReadVarInt()
			r.ReadUUID()
			spawned[r.ReadVarInt()] = body
		case protocol.IDPlaySetPassengers:
			vehicle, riders := servertest.ReadPassengers(c, data)
			passengers[vehicle] = riders
		}
	}
	c.ChatCommand(`summon cow 3.5 64 3.5 {NoAI:1b,NoGravity:1b,Passengers:[{id:"minecraft:pig",NoAI:1b},{id:"minecraft:text_display",Tags:["seat_text"],text:"Rider"}]}`)
	c.ChatCommand(`summon sheep 5.5 64 3.5 {NoAI:1b,NoGravity:1b,Passengers:[{id:"minecraft:chicken",NoAI:1b},{id:"minecraft:item_display"}]}`)
	c.SettleAndCollect(collect)
	servertest.RunTicks(t, srv, 2)
	c.SettleAndCollect(collect)

	cow, sheep := spawned[protocol.EntityTypeCow], spawned[protocol.EntityTypeSheep]
	pig, chicken := spawned[protocol.EntityTypePig], spawned[protocol.EntityTypeChicken]
	text, item := spawned[protocol.EntityTypeTextDisplay], spawned[protocol.EntityTypeItemDisplay]
	if cow == 0 || sheep == 0 || pig == 0 || chicken == 0 || text == 0 || item == 0 {
		t.Fatalf("missing spawn in %v", spawned)
	}
	check := func(vehicle int32, want ...int32) {
		t.Helper()
		if got := passengers[vehicle]; !slices.Equal(got, want) {
			t.Errorf("passengers for %d = %v, want %v", vehicle, got, want)
		}
	}
	check(cow, pig, text)
	check(sheep, chicken, item)

	clear(passengers)
	servertest.RunTicks(t, srv, 3)
	c.SettleAndCollect(collect)
	if len(passengers) != 0 {
		t.Errorf("unchanged seats were broadcast again: %v", passengers)
	}

	servertest.FreezeUntilHeld(t, srv)
	servertest.ReleaseTicks(t, srv)
	viewer := servertest.DialServer(t, srv).JoinKeeping("Viewer")
	servertest.HoldTicks(t, srv)
	viewer.SettleAndCollect(func(id int32, data []byte) {
		if id != protocol.IDPlaySetPassengers {
			return
		}
		vehicle, riders := servertest.ReadPassengers(viewer, data)
		// A mob rider's pairing also carries its mount's base list.
		if len(riders) > 1 {
			passengers[vehicle] = riders
		}
	})
	check(cow, pig, text)
	check(sheep, chicken, item)

	clear(passengers)
	c.ChatCommand(`ride @e[tag=seat_text,limit=1] dismount`)
	c.SettleAndCollect(collect)
	check(cow, pig)
	if _, sent := passengers[sheep]; sent {
		t.Errorf("dismount also sent sheep passengers: %v", passengers[sheep])
	}
}
