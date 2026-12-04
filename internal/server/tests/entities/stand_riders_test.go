package entities

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: RideCommand.mount, Entity.positionRider, EntityType.loadPassengersRecursive
func TestArmorStandAndMannequinRide(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Rider", servertest.OpsListing(t, "Rider"))
	servertest.HoldTicks(t, srv)
	c.Settle()

	spawned := map[int32]int32{}
	seats := map[int32][]int32{}
	collect := func(id int32, data []byte) {
		switch id {
		case protocol.IDPlaySpawnEntity:
			r := protocol.NewReader(data)
			body := r.ReadVarInt()
			r.ReadUUID()
			spawned[r.ReadVarInt()] = body
		case protocol.IDPlaySetPassengers:
			vehicle, riders := servertest.ReadPassengers(c, data)
			seats[vehicle] = riders
		}
	}
	const pig = "@e[tag=vehicle,limit=1]"
	const rider = "@e[tag=rider,limit=1]"
	run := func(line, want string) {
		t.Helper()
		if got := srv.RunRconLine(line); len(got) != 1 || got[0].Plain() != want {
			t.Fatalf("%s = %v, want %q", line, got, want)
		}
	}
	checkSeat := func(x, y float64) {
		t.Helper()
		for i, want := range []float64{x, y, 3.5} {
			value := livingData(t, c, rider, fmt.Sprintf("Pos[%d]", i))
			got, err := strconv.ParseFloat(strings.TrimSuffix(value, "d"), 64)
			if err != nil || got < want-0.00001 || got > want+0.00001 {
				t.Errorf("rider Pos[%d] = %s, want %v", i, value, want)
			}
		}
	}
	for _, tc := range []struct {
		kind, name string
		id         int32
		offset     float64
	}{
		{"armor_stand", "Armor Stand", protocol.EntityTypeArmorStand, 0},
		{"mannequin", "Mannequin", protocol.EntityTypeMannequin, 0.6}, // vanilla: Avatar.DEFAULT_VEHICLE_ATTACHMENT
	} {
		srv.RunRconLine(`summon pig 3.5 64 3.5 {NoAI:1b,NoGravity:1b,Tags:["vehicle"]}`)
		srv.RunRconLine(`summon ` + tc.kind + ` 7.5 64 3.5 {Tags:["rider"]}`)
		c.SettleAndCollect(collect)
		run("ride "+rider+" mount "+pig, tc.name+" started riding Pig")
		servertest.RunTicks(t, srv, 5)
		c.SettleAndCollect(collect)
		vehicleID := spawned[protocol.EntityTypePig]
		if got := seats[vehicleID]; !slices.Equal(got, []int32{spawned[tc.id]}) || spawned[tc.id] == 0 {
			t.Errorf("%s passenger packet = %v, spawned entities %v", tc.kind, got, spawned)
		}
		if got := livingData(t, c, pig, "Passengers[0].id"); !strings.Contains(got, "minecraft:"+tc.kind) {
			t.Errorf("pig passenger id = %s, want %s", got, tc.kind)
		}
		// vanilla: EntityTypes.PIG passengerAttachments(0.86875f)
		checkSeat(3.5, 64.86875-tc.offset)
		srv.RunRconLine("tp " + pig + " 13.5 64 3.5")
		servertest.RunTicks(t, srv, 5)
		c.SettleAndCollect(func(id int32, data []byte) {
			switch id {
			case protocol.IDPlayEntityPosition, protocol.IDPlayEntityPositionRot, protocol.IDPlayTeleportEntity:
				if protocol.NewReader(data).ReadVarInt() == spawned[tc.id] {
					t.Errorf("mounted %s received its own movement packet %#x", tc.kind, id)
				}
			}
		})
		checkSeat(13.5, 64.86875-tc.offset)

		run("ride "+rider+" dismount", tc.name+" stopped riding Pig")
		c.SettleAndCollect(collect)
		if got := seats[vehicleID]; len(got) != 0 {
			t.Errorf("dismount passenger packet = %v, want empty", got)
		}
		before := livingData(t, c, rider, "Pos[0]")
		srv.RunRconLine("tp " + pig + " 3.5 64 3.5")
		servertest.RunTicks(t, srv, 5)
		c.Settle()
		if got := livingData(t, c, rider, "Pos[0]"); got != before {
			t.Errorf("dismounted rider x = %s, want %s", got, before)
		}
		srv.RunRconLine("kill " + rider)
		srv.RunRconLine("kill " + pig)
		c.Settle()
	}

	srv.RunRconLine(`summon pig 3.5 64 3.5 {NoAI:1b,NoGravity:1b,Tags:["loaded"],Passengers:[{id:"armor_stand",Tags:["loaded_rider"],Passengers:[{id:"mannequin"}]}]}`)
	servertest.RunTicks(t, srv, 5)
	c.SettleAndCollect(collect)
	vehicle := "@e[tag=loaded,limit=1]"
	for _, want := range []struct{ path, id string }{
		{"Passengers[0].id", "minecraft:armor_stand"},
		{"Passengers[0].Passengers[0].id", "minecraft:mannequin"},
	} {
		if got := livingData(t, c, vehicle, want.path); !strings.Contains(got, want.id) {
			t.Errorf("%s = %s, want %s", want.path, got, want.id)
		}
	}
	pigID, standID := spawned[protocol.EntityTypePig], spawned[protocol.EntityTypeArmorStand]
	if got := seats[pigID]; pigID == 0 || standID == 0 || !slices.Equal(got, []int32{standID}) {
		t.Errorf("summoned pig passengers = %v, spawned entities %v", got, spawned)
	}

	run("kill "+vehicle, "Killed Pig")
	servertest.RunTicks(t, srv, 30)
	var pigRemoved, movedAfterRemoval bool
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayRemoveEntities:
			pigRemoved = pigRemoved || slices.Contains(servertest.RemovedIDs(t, data), pigID)
		case protocol.IDPlayEntityPosition, protocol.IDPlayEntityPositionRot, protocol.IDPlayTeleportEntity:
			if protocol.NewReader(data).ReadVarInt() == standID {
				if !pigRemoved {
					t.Errorf("stand moved before the pig's removal (packet %#x)", id)
				}
				movedAfterRemoval = pigRemoved
			}
		}
	})
	if !movedAfterRemoval {
		t.Errorf("stand never moved after the pig's removal (pig removed: %t)", pigRemoved)
	}
}
