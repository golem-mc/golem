package server

import (
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/google/uuid"
)

type collisionPass uint8

const (
	mobCollisions collisionPass = iota
	itemCollisions
	orbCollisions
	tntCollisions
	armorStandCollisions
	fallingCollisions
	collisionPassCount
)

// hardEntityCollision reads live bodies for a collision query without a moving entity.
// vanilla: EntityGetter.getEntityCollisions
func (s *Server) hardEntityCollision(w *world.World, box entity.AABB) bool {
	box = box.Inflate(1e-7)
	s.boatsMu.Lock()
	for _, it := range s.boats {
		if it.w == w && !it.boat.Dead && box.Crosses(entity.NewAABB(it.boat.Box())) {
			s.boatsMu.Unlock()
			return true
		}
	}
	s.boatsMu.Unlock()

	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, m := range s.herdOf(w).herd {
		if m.CollidesWithAny() && box.Crosses(entity.NewAABB(m.BlastBox())) {
			return true
		}
	}
	return false
}

// collidersByWorld reads solid bodies before a mover takes its own lock.
// Each pass owns its storage; queries and rebuilds run on the tick goroutine.
// vanilla: EntityGetter.getEntityCollisions, Entity.canCollideWith
//
// When boats exist, movers reports each body by its world and place under
// its kind's lock. Only the boat hulls within a chunk of one are read.
func (s *Server) collidersByWorld(pass collisionPass, movers func(add func(w *world.World, x, z float64))) map[*world.World]entity.World {
	dims := s.allDims()
	itemRides := pass == itemCollisions && s.ridingBodies.Load() != 0
	for _, dim := range dims {
		dim.passHulls = dim.passHulls[:0]
		if pass == itemCollisions {
			w := &dim.colliders[pass]
			w.hullIDs = w.hullIDs[:0]
			clear(w.mountRoots)
			clear(w.rideHeads)
		}
	}
	s.boatsMu.Lock()
	hasBoats := len(s.boats) != 0
	s.boatsMu.Unlock()
	if hasBoats {
		for _, dim := range dims {
			dim.moverReach.reset()
		}
		// movers takes its kind's lock, so collect reach before locking boats again.
		movers(func(w *world.World, x, z float64) {
			for _, dim := range dims {
				if dim.w == w {
					dim.moverReach.addBox(x, 0, z, x, 0, z)
					return
				}
			}
		})
		s.boatsMu.Lock()
		for _, dim := range dims {
			eachVehicleNear(dim, &dim.moverReach, s.boats, &s.boatChunks, func(it *boatEntity) (*world.World, float64, float64, bool) {
				return it.w, it.boat.X, it.boat.Z, it.boat.Dead
			}, func(it *boatEntity) {
				dim.passHulls = append(dim.passHulls, entity.NewAABB(it.boat.Box()))
				if itemRides {
					w := &dim.colliders[pass]
					w.hullIDs = append(w.hullIDs, it.uuid)
				}
			})
		}
		s.boatsMu.Unlock()
	}
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	out := s.colliderMaps[pass]
	if out == nil {
		out = make(map[*world.World]entity.World, len(dims))
		s.colliderMaps[pass] = out
	}
	clear(out)
	hasItemRideCollisions := false
	for _, dim := range dims {
		herd := dim.mobs.herd
		if dim.mobs.colliders == 0 {
			herd = nil
		}
		w := &dim.colliders[pass]
		out[dim.w] = w.reset(dim.w, dim.passHulls, herd, false)
		hasItemRideCollisions = hasItemRideCollisions || itemRides && len(w.Boxes) != 0
	}
	if hasItemRideCollisions {
		s.indexItemRideCollisions(dims)
	}
	return out
}

type mobCollisionWorld struct {
	entity.Bodies
	grid entity.BoxGrid
	mobs map[*entity.Mob]int32
	// shulkers marks the shulker hulls in Boxes.
	shulkers []bool
	skip     []int32
	riders   []*entity.Mob
	// Reuse the view until the current mover's synchronous tick returns.
	view entity.Bodies

	hullIDs    []uuid.UUID
	mountRoots map[uuid.UUID]uuid.UUID
	rideHeads  map[uuid.UUID]int32
	rideNext   []int32 // links are box indices plus one, with zero ending the list
}

// reset requires mobsMu; the hulls were read before taking it. markShulkers
// builds the mask ForMob drops for a shulker; only the mob pass reads it. The
// returned view is valid until this dimension's same pass rebuilds it next tick.
func (w *mobCollisionWorld) reset(level *world.World, hulls []entity.AABB, herd entity.Mobs, markShulkers bool) entity.World {
	w.World = level
	w.Boxes = append(w.Boxes[:0], hulls...)
	w.grid.Cell = 4
	w.grid.Reset()
	w.Grid = &w.grid
	clear(w.mobs)
	if markShulkers {
		w.shulkers = slices.Grow(w.shulkers[:0], len(hulls))[:len(hulls)]
		clear(w.shulkers)
	}
	for _, m := range herd {
		if m.CollidesWithAny() {
			if w.mobs == nil {
				w.mobs = make(map[*entity.Mob]int32)
			}
			w.mobs[m] = int32(len(w.Boxes))
			if markShulkers {
				w.shulkers = append(w.shulkers, m.IsShulker())
			}
			w.Boxes = append(w.Boxes, entity.NewAABB(m.BlastBox()))
		}
	}
	for i, box := range w.Boxes {
		w.grid.Add(int32(i), box)
	}
	if len(w.Boxes) == 0 {
		return level
	}
	return w
}

// ForMob excludes the mover and its current ride tree, and for a shulker
// every shulker hull: its tick reads those live from the herd, and a hull
// recorded before the tick would still block where a carried shulker left.
// Called under mobsMu; the view lasts until the next mover's synchronous
// tick starts.
// vanilla: Entity.isPassengerOfSameVehicle
func (w *mobCollisionWorld) ForMob(m *entity.Mob) entity.World {
	w.view = w.Bodies
	b := &w.view
	w.skip = w.skip[:0]
	if m.IsShulker() {
		b.Drop = w.shulkers
	}
	w.riders = append(w.riders, m.RootVehicle())
	for len(w.riders) > 0 {
		last := len(w.riders) - 1
		other := w.riders[last]
		w.riders[last] = nil
		w.riders = w.riders[:last]
		if index, ok := w.mobs[other]; ok {
			w.skip = append(w.skip, index)
		}
		w.riders = append(w.riders, other.Passengers...)
	}
	b.Skip = w.skip
	return b
}

// Snapshot the ride trees under mobsMu before taking itemsMu.
func (s *Server) indexItemRideCollisions(dims []*dimension) {
	parents := s.itemRideParents
	clear(parents)
	s.fixturesMu.Lock()
	for _, mount := range s.bodyMounts {
		if _, ok := mount.body.(*itemEntity); !ok {
			continue
		}
		dim := s.dimensionOfWorld(mount.w)
		w := &dim.colliders[itemCollisions]
		if len(w.Boxes) == 0 {
			continue
		}
		if len(parents) == 0 {
			if parents == nil {
				parents = make(map[uuid.UUID]uuid.UUID, len(s.bodyMounts))
				s.itemRideParents = parents
			}
			for _, rider := range s.bodyMounts {
				parents[rider.rider] = rider.vehicle
			}
		}
		if w.mountRoots == nil {
			w.mountRoots = make(map[uuid.UUID]uuid.UUID)
		}
		if _, ok := w.mountRoots[mount.vehicle]; !ok {
			w.mountRoots[mount.vehicle] = collisionRideRoot(mount.vehicle, dim.mobs, parents)
		}
	}
	s.fixturesMu.Unlock()
	for _, dim := range dims {
		w := &dim.colliders[itemCollisions]
		if len(w.mountRoots) == 0 {
			continue
		}
		if w.rideHeads == nil {
			w.rideHeads = make(map[uuid.UUID]int32)
		}
		w.rideNext = slices.Grow(w.rideNext[:0], len(w.Boxes))[:len(w.Boxes)]
		for _, root := range w.mountRoots {
			w.rideHeads[root] = 0
		}
		for i, id := range w.hullIDs {
			w.linkRideCollider(id, int32(i))
		}
		for mob, i := range w.mobs {
			root := collisionRideRoot(dim.mobs.book[mob].uuid, dim.mobs, parents)
			w.linkRideCollider(root, i)
		}
	}
}

func (w *mobCollisionWorld) linkRideCollider(root uuid.UUID, i int32) {
	if head, ok := w.rideHeads[root]; ok {
		w.rideNext[i], w.rideHeads[root] = head, i+1
	}
}

func collisionRideRoot(id uuid.UUID, herd *mobHerd, parents map[uuid.UUID]uuid.UUID) uuid.UUID {
	for range seatDepthLimit {
		if parent, ok := parents[id]; ok {
			id = parent
			continue
		}
		mob := herd.byUUID[id]
		if mob == nil {
			break
		}
		root := mob.RootVehicle()
		if root.RidesVehicle && root.Carrier != uuid.Nil {
			id = root.Carrier
			continue
		}
		if ent := herd.book[root]; ent != nil {
			id = ent.uuid
		}
		break
	}
	return id
}

func (w *mobCollisionWorld) forItem(vehicle uuid.UUID) entity.World {
	root, mounted := w.mountRoots[vehicle]
	head := w.rideHeads[root]
	if !mounted || head == 0 {
		return w
	}
	w.skip = w.skip[:0]
	for link := head; link != 0; link = w.rideNext[link-1] {
		w.skip = append(w.skip, link-1)
	}
	w.view = w.Bodies
	w.view.Skip = w.skip
	return &w.view
}

// moversOf reports a kind's bodies to collidersByWorld under its lock.
func moversOf[T any](s *Server, mu *sync.Mutex, list *[]T, at func(T) (*world.World, float64, float64)) func(add func(*world.World, float64, float64)) {
	return func(add func(*world.World, float64, float64)) {
		s.lockTick(mu)
		defer s.unlockTick(mu)
		for _, it := range *list {
			add(at(it))
		}
	}
}
