package server

import (
	"testing"

	"github.com/golem-mc/golem/nbt"
	"github.com/google/uuid"
)

func TestFixtureRidersHoistAndNest(t *testing.T) {
	vehicle, rider := uuid.New(), uuid.New()
	display := nbt.Compound{"id": nbt.String("minecraft:item_display"), "UUID": nbt.UUIDToIntArray(rider)}
	pig := nbt.Compound{
		"id": nbt.String("minecraft:pig"), "UUID": nbt.UUIDToIntArray(vehicle),
		"Passengers": nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{display}},
	}
	hoisted := hoistFixtureRiders([]nbt.Tag{pig})
	if len(hoisted) != 2 {
		t.Fatalf("hoisted %d tags, want 2", len(hoisted))
	}
	if _, has := hoisted[0].(nbt.CompoundTag).Entries()["Passengers"]; has {
		t.Error("vehicle keeps its Passengers after the hoist")
	}
	if _, has := hoisted[1].(nbt.CompoundTag).Entries()[savedVehicleKey]; !has {
		t.Error("hoisted rider carries no vehicle marker")
	}
	nested := nestFixtureRiders(hoisted)
	if len(nested) != 1 {
		t.Fatalf("nested %d tags, want 1", len(nested))
	}
	list, _ := nbt.Get[nbt.List](nested[0].(nbt.CompoundTag).Entries(), "Passengers")
	if len(list.Items) != 1 {
		t.Fatalf("nested Passengers = %v", list.Items)
	}
	if _, has := list.Items[0].(nbt.CompoundTag).Entries()[savedVehicleKey]; has {
		t.Error("marker survives the nest")
	}
}
