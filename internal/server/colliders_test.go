package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
)

func TestItemCollidersScanMoversOnlyWithBoats(t *testing.T) {
	w := &world.World{}
	dim := &dimension{w: w, mobs: &mobHerd{}}
	s := withDims(&Server{}, []*dimension{dim})
	const x, y, z = 2.5, 64.0, 2.5
	scans := 0
	movers := func(add func(*world.World, float64, float64)) {
		scans++
		add(w, x, z)
	}

	if got := s.collidersByWorld(itemCollisions, movers)[w]; got != w || scans != 0 {
		t.Errorf("initial empty pass returned %T with %d mover scans, want the world and no scans", got, scans)
	}

	boat := entity.NewBoat(1, x, y, z, 0)
	s.boats = []*boatEntity{{w: w, boat: boat}}
	scans = 0
	got := s.collidersByWorld(itemCollisions, movers)[w]
	if scans != 1 {
		t.Errorf("occupied pass scanned movers %d times, want one", scans)
	}
	if view, ok := got.(*mobCollisionWorld); !ok || len(view.Boxes) != 1 || view.Boxes[0] != entity.NewAABB(boat.Box()) {
		t.Errorf("occupied pass returned %v, want the nearby boat hull", got)
	}

	s.boats = nil
	scans = 0
	if got := s.collidersByWorld(itemCollisions, movers)[w]; got != w || scans != 0 {
		t.Errorf("empty pass after removal returned %T with %d mover scans, want the world and no scans", got, scans)
	}
}
