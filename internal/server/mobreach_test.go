package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
)

func TestCrammingMobReachSkipsWithoutVehicles(t *testing.T) {
	w := new(world.World)
	mob := entity.NewMob(entity.TypeCow, 1, 0.5, 64, 0.5, 1)
	dim := &dimension{w: w, mobs: &mobHerd{herd: entity.Mobs{mob}}}
	s := new(Server)
	dims := []*dimension{dim}
	s.dimsList.Store(&dims)
	in := new(mobTickInputs)

	s.readMobReach()
	if got := len(dim.reach.list); got != 0 {
		t.Fatalf("without vehicles, filed %d chunks of mob reach", got)
	}

	s.boats = []*boatEntity{{w: w, boat: entity.NewBoat(2, 0.5, 64, 0.5, 0)}}
	s.readMobReach()
	if got := len(s.nearHullsByWorld()[w]); got != 1 {
		t.Fatalf("with a boat in mob reach, got %d hulls, want 1", got)
	}
	s.readMobVehicleCrowds(in)
	if got := len(dim.vehicles.Bodies); got != 1 {
		t.Fatalf("with a boat in mob reach, got %d cramming bodies, want 1", got)
	}

	s.boats = nil
	s.readMobReach()
	// A vehicle arriving between the reach and vehicle reads must use the next tick's reach.
	s.minecarts = []*minecartEntity{{w: w, cart: entity.NewMinecart(3, 0.5, 64, 0.5)}}
	if got := len(s.nearHullsByWorld()[w]); got != 0 {
		t.Fatalf("after removing the last boat, got %d hulls", got)
	}
	s.readMobVehicleCrowds(in)
	if got := len(dim.vehicles.Bodies); got != 0 {
		t.Fatalf("after skipping reach, got %d cramming bodies", got)
	}

	s.readMobReach()
	s.readMobVehicleCrowds(in)
	if got := len(dim.vehicles.Bodies); got != 1 {
		t.Fatalf("with a minecart in mob reach, got %d cramming bodies, want 1", got)
	}
}
