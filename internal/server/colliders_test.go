package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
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

func TestItemCollidersKeepOnlyTheRidersTree(t *testing.T) {
	s, w := newTrackerBenchServer(t)
	dim := s.dimensionOfWorld(w)
	const x, y, z = 2.5, 65.0, 3.5
	spawn := func() *mobEntity {
		return s.standMobArriving(dim, entity.TypeShulker, x, y, z, 0, nil, false, "", false, nil)
	}
	parent, child, other := spawn(), spawn(), spawn()
	entity.Ride(parent.mob, child.mob)
	orb := s.spawnOrb(w, x, y, z, 0, 0, 0, 1)
	if s.linkBodyRider(orb, other.uuid, other.mob.ID) == nil {
		t.Fatal("could not mount orb")
	}
	item := s.spawnItem(w, protocol.ItemStack{ItemID: int32(registry.ItemStone), Count: 1}, x, y, z, 0, 0, 0, -1)
	mount := s.linkBodyRider(item, child.uuid, child.mob.ID)
	if mount == nil {
		t.Fatal("could not mount item")
	}

	view := s.collidersByWorld(itemCollisions, nil)[w].(*mobCollisionWorld)
	if len(view.RideRoots) != 2 || view.RideRoots[view.mobs[parent.mob]] != parent.uuid || view.RideRoots[view.mobs[child.mob]] != parent.uuid {
		t.Fatalf("hull roots = %v, want only the two shulkers in the item's tree", view.RideRoots)
	}
	boxes := view.forItem(mount.itemCollisionRoot).(entity.BodyWorld).BodyBoxes(entity.NewAABB(parent.mob.BlastBox()).Inflate(4))
	if len(boxes) != 1 || boxes[0] != entity.NewAABB(other.mob.BlastBox()) {
		t.Fatalf("rider collides with %v, want only the unrelated shulker", boxes)
	}
	if !s.unlinkBodyRider(mount) {
		t.Fatal("could not dismount item")
	}
	view = s.collidersByWorld(itemCollisions, nil)[w].(*mobCollisionWorld)
	if s.ridingItems.Load() != 0 || len(view.RideRoots) != 0 {
		t.Fatalf("item dismounted with the orb still riding: %d riding items, hull roots %v", s.ridingItems.Load(), view.RideRoots)
	}
}
