package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/google/uuid"
)

func TestMobPairingKeepsVehicleAfterRiderIsForgotten(t *testing.T) {
	cow := &mobEntity{mob: entity.NewMob(entity.TypeCow, 1, 0.5, 64, 0.5, 1), uuid: uuid.New()}
	pig := &mobEntity{mob: entity.NewMob(entity.TypePig, 2, 0.5, 64, 0.5, 2), uuid: uuid.New()}
	herd := newMobHerd(nil)
	herd.remember(cow)
	herd.remember(pig)
	entity.Ride(cow.mob, pig.mob)
	herd.forget(pig.mob)

	for _, packet := range mobPairingPackets(pig) {
		if packet.id != protocol.IDPlaySetPassengers {
			continue
		}
		r := protocol.NewReader(packet.data)
		vehicle, count, rider := r.ReadVarInt(), r.ReadVarInt(), r.ReadVarInt()
		if vehicle != cow.mob.ID || count != 1 || rider != pig.mob.ID || r.Err() != nil {
			t.Fatalf("passenger packet = vehicle %d, count %d, rider %d, read error %v; want vehicle %d with rider %d",
				vehicle, count, rider, r.Err(), cow.mob.ID, pig.mob.ID)
		}
		return
	}
	t.Fatal("rider pairing did not send Set Passengers")
}
