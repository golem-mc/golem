package server

import (
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/google/uuid"
)

type departure struct {
	kind   savedKind
	body   any
	w      *world.World
	pos    world.ChunkPos
	tag    nbt.CompoundTag
	boxed  bool
	riders []*mobEntity
}

func (s *Server) sweepDepartingEntities() []departure {
	var out []departure
	var held *sync.Mutex
	defer func() {
		if held != nil {
			s.unlockTick(held)
		}
	}()
	for _, k := range savedKinds {
		mu := k.saveLock(s)
		if mu == nil {
			continue
		}
		if mu != held {
			if held != nil {
				s.unlockTick(held)
				held = nil
			}
			s.lockTick(mu)
			held = mu
		}
		out = k.sweep(s, out)
	}
	return out
}

func (s *Server) liveEntityTags() map[*world.World]map[world.ChunkPos][]nbt.Tag {
	tags := make(map[*world.World]map[world.ChunkPos][]nbt.Tag)
	var held *sync.Mutex
	for _, k := range savedKinds {
		mu := k.saveLock(s)
		if mu == nil {
			continue
		}
		if mu != held {
			if held != nil {
				held.Unlock()
			}
			mu.Lock()
			held = mu
		}
		k.collectTags(s, tags)
	}
	if held != nil {
		held.Unlock()
	}
	return tags
}

func (s *Server) liveEntityUUIDs() map[uuid.UUID]bool {
	known := make(map[uuid.UUID]bool)
	s.liveEntityUUIDsInto(known)
	return known
}

func (s *Server) liveEntityUUIDsInto(known map[uuid.UUID]bool) {
	for _, k := range savedKinds {
		k.scanUUIDs(s, known)
	}
}

func (s *Server) liveEntityUUID(want uuid.UUID) bool {
	for _, k := range savedKinds {
		if k.hasLive(s, want) {
			return true
		}
	}
	return false
}

func summonLoaded[B comparable](s *Server, w *world.World, x, z float64, compound nbt.Compound,
	ofTag func(*Server, *world.World, nbt.Compound) B, uuidOf func(B) uuid.UUID) (B, error) {
	pos := world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}
	if woken, fresh := s.wakeChunkOnce(s.dimensionOfWorld(w), pos); fresh {
		s.registerWake(woken)
	}
	w.Acquire(pos)
	b := ofTag(s, w, compound)
	w.Release(pos)
	var none B
	if b == none {
		return none, errNotSimulated
	}
	if s.liveEntityUUID(uuidOf(b)) {
		return none, command.ErrDuplicateUUID
	}
	return b, nil
}

func (s *Server) readd(d departure) { d.kind.readd(s, d.body) }

const savedKindCount = 20

type wakeResult struct {
	mobs   []*mobEntity
	bodies [savedKindCount][]any

	teams     []tagTeam
	seats     []vehicleSeat
	bodySeats []savedBodySeat
}

func (r *wakeResult) addBodySeat(body bodyRider, tag nbt.Compound) {
	if vehicle := entityUUIDFieldOf(tag, savedVehicleKey); vehicle != uuid.Nil {
		r.bodySeats = append(r.bodySeats, savedBodySeat{body: body, vehicle: vehicle})
	}
}

type vehicleSeat struct {
	rider *mobEntity
	cart  *minecartEntity
	boat  *boatEntity
}

func (r *wakeResult) add(o wakeResult) {
	r.mobs = append(r.mobs, o.mobs...)
	for i := range r.bodies {
		r.bodies[i] = append(r.bodies[i], o.bodies[i]...)
	}
	r.teams = append(r.teams, o.teams...)
	r.seats = append(r.seats, o.seats...)
	r.bodySeats = append(r.bodySeats, o.bodySeats...)
}

func wasWritten(d departure, written map[*world.World]map[world.ChunkPos]struct{}) bool {
	chunks, ok := written[d.w]
	if !ok {
		return false
	}
	_, ok = chunks[d.pos]
	return ok
}

func (s *Server) removeDeparture(d departure) {
	d.kind.unseat(s, d.body)
	s.broadcastWorld(d.w, protocol.IDPlayRemoveEntities,
		removeEntitiesPayload([]int32{d.kind.idOf(d.body)}))
}

func (s *Server) settleDepartures(departures []departure, written map[*world.World]map[world.ChunkPos]struct{}) {
	for _, d := range departures {
		if d.boxed && wasWritten(d, written) {
			s.removeDeparture(d)
			continue
		}
		s.readd(d)
	}
}

// Owners resolve after every mob is added.
func (s *Server) registerWake(woken wakeResult) {
	for _, ent := range woken.mobs {
		s.addMob(ent)
	}
	for _, ent := range woken.mobs {
		if ent.mob.Jockey == entity.JockeyZombieNautilus || ent.mob.Jockey == entity.JockeyStructureNautilus {
			s.resolveJockey(s.dimensionOfWorld(ent.w), ent)
		}
	}
	if len(woken.mobs) > 0 {
		s.relinkVexOwners()
	}
	for _, slot := range wakeOrder {
		if bodies := woken.bodies[slot]; len(bodies) > 0 {
			savedKinds[slot].register(s, bodies)
		}
		if slot == minecartSlot {
			for _, seat := range woken.seats {
				if seat.cart != nil {
					s.mountMobOnMinecart(seat.rider, seat.cart, true)
				} else {
					s.mountMobOnBoat(seat.rider, seat.boat)
				}
			}
		}
	}
	for _, seat := range woken.bodySeats {
		s.linkBodyRider(seat.body, seat.vehicle, 0)
	}
	for _, t := range woken.teams {
		s.joinTagTeam(t)
	}
}

func (s *Server) wakeArrivalChunk(dim *dimension, spot world.SpawnPos) {
	pos := world.ChunkPos{X: world.ChunkOf(float64(spot.X)), Z: world.ChunkOf(float64(spot.Z))}
	if woken, fresh := s.wakeChunkOnce(dim, pos); fresh {
		s.registerWake(woken)
	}
}

func (s *Server) wakeChunkOnce(dim *dimension, pos world.ChunkPos) (wakeResult, bool) {
	h := dim.mobs
	s.mobsMu.Lock()
	_, awake := h.woken[pos]
	s.mobsMu.Unlock()
	if awake {
		return wakeResult{}, false
	}
	known := s.liveEntityUUIDs()
	s.mobsMu.Lock()
	// RCON runs commands on its own goroutine, so another may have woken it.
	if _, ok := h.woken[pos]; ok {
		s.mobsMu.Unlock()
		return wakeResult{}, false
	}
	for _, ent := range h.book {
		known[ent.uuid] = true
	}
	h.woken[pos] = struct{}{}
	woken := h.wake(pos, s, known, false)
	s.mobsMu.Unlock()
	return woken, true
}

func (s *Server) resolveOwner(identity uuid.UUID) int32 {
	if owner := s.relatedByUUID(identity); owner != nil {
		return owner.EntityID()
	}
	return 0
}
