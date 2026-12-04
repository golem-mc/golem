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
	itemRides := pass == itemCollisions && s.ridingItems.Load() != 0
	for _, dim := range dims {
		dim.passHulls = dim.passHulls[:0]
		w := &dim.colliders[pass]
		clear(w.RideRoots)
		clear(w.itemRoots)
	}
	s.boatsMu.Lock()
	hasBoats := len(s.boats) != 0
	s.boatsMu.Unlock()
	var itemSeats *seatScratch
	if itemRides {
		itemSeats = s.itemRideGroups(hasBoats)
	}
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
					i := dim.colliders[pass].recordItemHull(len(dim.passHulls)-1, it.uuid)
					if i != 0 {
						riders := itemSeats.itemGroups[i-1]
						boatSeatPointsAt(it, 0, len(riders), riders)
						itemSeats.itemGroups[i-1] = nil
					}
				}
			})
		}
		s.boatsMu.Unlock()
	}
	if itemRides {
		s.snapshotItemSeats(itemSeats.itemGroups)
		itemSeats.release()
	}
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	out := s.colliderMaps[pass]
	if out == nil {
		out = make(map[*world.World]entity.World, len(dims))
		s.colliderMaps[pass] = out
	}
	clear(out)
	for _, dim := range dims {
		herd := dim.mobs.herd
		if dim.mobs.colliders == 0 {
			herd = nil
		}
		w := &dim.colliders[pass]
		var rideRoot func(*entity.Mob) uuid.UUID
		if len(w.itemRoots) != 0 && len(herd) != 0 {
			rideRoot = func(m *entity.Mob) uuid.UUID {
				if m.RidesVehicle {
					return s.collisionRideRoot(m.UUID, dim.mobs)
				}
				return m.UUID
			}
		}
		out[dim.w] = w.reset(dim.w, dim.passHulls, herd, false, rideRoot)
	}
	return out
}

func (s *Server) itemRideGroups(hasBoats bool) *seatScratch {
	scratch := seatScratchPool.Get().(*seatScratch)
	s.mobsMu.Lock()
	for vehicle, group := range s.bodyMountsByVehicle {
		if group.items == 0 {
			continue
		}
		scratch.itemGroups = append(scratch.itemGroups, group.riders)
		dim := s.dimensionOfWorld(group.riders[0].w)
		if !hasBoats && dim.mobs.colliders == 0 {
			continue
		}
		root := s.collisionRideRoot(vehicle, dim.mobs)
		for _, mount := range group.riders {
			if _, ok := mount.body.(*itemEntity); ok {
				mount.itemCollisionRoot = root
			}
		}
		w := &dim.colliders[itemCollisions]
		if w.itemRoots == nil {
			w.itemRoots = make(map[uuid.UUID]int)
		}
		if root == vehicle {
			w.itemRoots[root] = len(scratch.itemGroups)
		} else if _, ok := w.itemRoots[root]; !ok {
			w.itemRoots[root] = 0
		}
	}
	s.mobsMu.Unlock()
	return scratch
}

type mobCollisionWorld struct {
	entity.Bodies
	grid entity.BoxGrid
	mobs map[*entity.Mob]int32
	// shulkers marks the shulker hulls in Boxes.
	shulkers  []bool
	skip      []int32
	riders    []*entity.Mob
	view      entity.Bodies
	itemRoots map[uuid.UUID]int // A positive index identifies the root vehicle's item group.
}

// reset requires mobsMu; the hulls were read before taking it. markShulkers
// builds the mask ForMob drops for a shulker; only the mob pass reads it. The
// returned view is valid until this dimension's same pass rebuilds it next tick.
func (w *mobCollisionWorld) reset(level *world.World, hulls []entity.AABB, herd entity.Mobs, markShulkers bool, rideRoot func(*entity.Mob) uuid.UUID) entity.World {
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
			if rideRoot != nil {
				w.recordItemHull(len(w.Boxes), rideRoot(m))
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

// The caller holds mobsMu.
func (s *Server) collisionRideRoot(id uuid.UUID, herd *mobHerd) uuid.UUID {
	for range seatDepthLimit {
		if mount := s.bodyMountsByRider[id]; mount != nil {
			id = mount.vehicle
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

func (w *mobCollisionWorld) recordItemHull(index int, root uuid.UUID) int {
	if group, ok := w.itemRoots[root]; ok {
		if w.RideRoots == nil {
			w.RideRoots = make(map[int32]uuid.UUID)
		}
		w.RideRoots[int32(index)] = root
		return group
	}
	return 0
}

func (w *mobCollisionWorld) forItem(root uuid.UUID) entity.World {
	if root == uuid.Nil || len(w.RideRoots) == 0 {
		return w
	}
	w.view = w.Bodies
	w.view.MoverRideRoot = root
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
