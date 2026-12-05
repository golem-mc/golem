package server

import (
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
)

type minecartMobSeat struct {
	ent      *mobEntity
	it       *minecartEntity
	w        *world.World
	x, y, z  float64
	dismount bool
	dx, dz   int32
}

// Release minecartsMu before taking mobsMu to write mob seats.
func (s *Server) seatMinecartMobs(seats []minecartMobSeat) {
	if len(seats) == 0 {
		return
	}
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, st := range seats {
		ent, m := st.ent, st.ent.mob
		if ent.cart != st.it {
			continue
		}
		if st.dismount {
			ent.cart = nil
			m.RidesVehicle = false
			m.BoardingCooldown = boardingCooldown
			m.SetPos(minecartMobDismountSpot(m, st.w, st.x, st.y, st.z, st.dx, st.dz))
			continue
		}
		m.SetPos(entity.MinecartMobSeat(m, st.x, st.y, st.z))
		m.MountX, m.MountZ, m.MountHalf = st.x, st.z, entity.MinecartHalfWidth
		m.VX, m.VY, m.VZ = 0, 0, 0
		m.FallDistance = 0
	}
}

func minecartMobDismountSpot(m *entity.Mob, w *world.World, x, y, z float64, dx, dz int32) (float64, float64, float64) {
	return rules.MinecartDismountSpot(w, x, y, z, dx, dz,
		[]rules.DismountPose{{Dims: rules.PlayerDimensions{Width: m.BbWidth(), Height: m.BbHeight()}}})
}

// Seat the mob without ever holding minecartsMu and mobsMu together.
func (s *Server) mountMobOnMinecart(ent *mobEntity, it *minecartEntity, force bool) bool {
	return s.seatMobOnMinecart(ent, it, force, true)
}

func (s *Server) seatMobOnMinecart(ent *mobEntity, it *minecartEntity, force, sendEvent bool) bool {
	s.mobsMu.Lock()
	ok := !ent.seated() && ent.mob.Alive() && (force || ent.mob.CanRide())
	s.mobsMu.Unlock()
	if !ok {
		return false
	}
	s.minecartsMu.Lock()
	if it.cart.Dead || slices.Contains(it.mobs, ent) || it.w != ent.w ||
		(!force && (len(it.passengers) > 0 || len(it.mobs) > 0)) {
		s.minecartsMu.Unlock()
		return false
	}
	it.mobs = append(it.mobs, ent)
	w, id, ids := it.w, it.cart.ID, it.passengerIDs()
	x, y, z := it.cart.X, it.cart.Y, it.cart.Z
	s.minecartsMu.Unlock()

	var (
		drop    mobLeashDrop
		dropped bool
	)
	s.mobsMu.Lock()
	m := ent.mob
	ent.cart = it
	m.Carrier = it.uuid
	m.StartRiding()
	if holder := m.RemoveLeash(); holder != 0 {
		drop = mobLeashDrop{w: ent.w, mobID: m.ID, holder: holder, x: m.X, y: m.Y, z: m.Z}
		dropped = true
	}
	m.SetPos(entity.MinecartMobSeat(m, x, y, z))
	m.MountX, m.MountZ, m.MountHalf = x, z, entity.MinecartHalfWidth
	s.mobsMu.Unlock()

	if dropped {
		s.finishLeashDrop(drop, true)
	}
	if sendEvent {
		s.gameEvent(w, rules.GameEventEntityMount, x, y, z, rules.GameEventContext{Mob: ent.uuid})
	}
	s.broadcastWorld(w, protocol.IDPlaySetPassengers, setPassengersPayload(id, ids))
	return true
}

func (s *Server) mobLeftItsMinecart(ent *mobEntity) {
	s.removeMobFromMinecart(ent, true)
}

func (s *Server) removeMobFromMinecart(ent *mobEntity, reposition bool) {
	var (
		w          *world.World
		id         int32
		ids        []int32
		cx, cy, cz float64
		dx, dz     int32
		found      bool
	)
	s.minecartsMu.Lock()
	for _, it := range s.minecarts {
		i := slices.Index(it.mobs, ent)
		if i < 0 {
			continue
		}
		it.mobs = slices.Delete(it.mobs, i, i+1)
		w, id, ids = it.w, it.cart.ID, it.passengerIDs()
		cx, cy, cz = it.cart.X, it.cart.Y, it.cart.Z
		dx, dz = it.cart.MotionDir()
		found = true
		break
	}
	s.minecartsMu.Unlock()
	s.mobsMu.Lock()
	if ent.cart != nil {
		ent.cart = nil
		ent.mob.RidesVehicle = false
		ent.mob.BoardingCooldown = boardingCooldown
	}
	if found && reposition {
		m := ent.mob
		m.SetPos(minecartMobDismountSpot(m, w, cx, cy, cz, dx, dz))
	}
	s.mobsMu.Unlock()
	if found {
		s.gameEvent(w, rules.GameEventEntityDismount, cx, cy, cz, rules.GameEventContext{Mob: ent.uuid})
		s.broadcastWorld(w, protocol.IDPlaySetPassengers, setPassengersPayload(id, ids))
	}
}

func (s *Server) mobLeftItsVehicle(ent *mobEntity) {
	s.mobLeftItsBoat(ent)
	s.mobLeftItsMinecart(ent)
}

// Call without mobsMu.
func (s *Server) leaveBoatOrCartSeat(ent *mobEntity) {
	s.removeMobFromBoat(ent, false)
	s.removeMobFromMinecart(ent, false)
}

func (s *Server) mobTookOverMinecart(old, next *mobEntity) {
	s.mobsMu.Lock()
	it := old.cart
	if it != nil {
		old.cart = nil
		old.mob.RidesVehicle = false
	}
	s.mobsMu.Unlock()
	if it == nil {
		return
	}
	s.minecartsMu.Lock()
	it.mobs = slices.DeleteFunc(it.mobs, func(e *mobEntity) bool { return e == old })
	w, x, y, z := it.w, it.cart.X, it.cart.Y, it.cart.Z
	s.minecartsMu.Unlock()
	s.gameEvent(w, rules.GameEventEntityDismount, x, y, z, rules.GameEventContext{Mob: old.uuid})
	s.seatMobOnMinecart(next, it, false, false)
}

func (s *Server) carryMinecartMobs(from, to *minecartEntity, turn float32) {
	s.minecartsMu.Lock()
	mobs := from.mobs
	from.mobs = nil
	s.minecartsMu.Unlock()
	s.reseatMinecartMobs(mobs, from, to, turn)
}

func (s *Server) reseatMinecartMobs(mobs []*mobEntity, from, to *minecartEntity, turn float32) {
	s.minecartsMu.Lock()
	w, x, y, z := to.w, to.cart.X, to.cart.Y, to.cart.Z
	s.minecartsMu.Unlock()
	aboard := func(e *mobEntity) bool { return e.cart == from }
	for _, twin := range s.mobsAcross(mobs, aboard, w, x, y, z, turn) {
		s.seatMobOnMinecart(twin, to, true, false)
	}
}

const boardingCooldown = 60

type minecartPickup struct {
	it  *minecartEntity
	box entity.AABB
}

type pickupCandidate struct {
	ent *mobEntity
	id  int32
	box entity.AABB
}

type pickupCands struct {
	list []pickupCandidate
	grid entity.BoxGrid
}

// Choose the lowest entity ID for cart pickup. Vanilla takes the first search result.
func (s *Server) pickUpMobs(pickups []minecartPickup) {
	if len(pickups) == 0 {
		return
	}
	cands := s.pickupCands
	if cands == nil {
		cands = make(map[*world.World]*pickupCands)
		s.pickupCands = cands
	}
	defer func() {
		for _, wc := range cands {
			clear(wc.list)
			wc.list = wc.list[:0]
		}
	}()
	boxes := make(map[*world.World][]entity.AABB, 1)
	for _, p := range pickups {
		boxes[p.it.w] = append(boxes[p.it.w], p.box)
	}
	s.mobsMu.Lock()
	for w, list := range boxes {
		wc := cands[w]
		if wc == nil {
			wc = &pickupCands{}
			cands[w] = wc
		}
		wc.grid.Reset()
		h := s.herdOf(w)
		h.mobsNearBoxes(list, func(m *entity.Mob) bool {
			ent := h.record(m)
			if ent == nil || ent.seated() || !entity.MinecartBoardable(m) {
				return true
			}
			box := entity.NewAABB(m.BlastBox())
			for _, r := range list {
				if r.Crosses(box) {
					wc.list = append(wc.list, pickupCandidate{ent: ent, id: m.ID, box: box})
					break
				}
			}
			return true
		})
		for i, c := range wc.list {
			wc.grid.Add(int32(i), c.box)
		}
	}
	s.mobsMu.Unlock()
	var taken map[*mobEntity]bool
	for _, p := range pickups {
		var took *pickupCandidate
		wc := cands[p.it.w]
		wc.grid.Query(p.box, func(i int32) {
			c := &wc.list[i]
			if taken[c.ent] || !p.box.Crosses(c.box) {
				return
			}
			if took == nil || c.id < took.id {
				took = c
			}
		})
		if took != nil && s.mountMobOnMinecart(took.ent, p.it, false) {
			if taken == nil {
				taken = make(map[*mobEntity]bool)
			}
			taken[took.ent] = true
		}
	}
}
