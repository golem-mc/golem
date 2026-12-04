package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/google/uuid"
)

// Chunk entity files for the non-mob kinds (items, arrows, orbs, primed TNT,
// falling blocks, paintings, frames, boats, minecarts, thrown bodies,
// clouds, rockets, eyes of ender, fangs), following the mobs: one wake per chunk
// per load under the mob lock, the file written whole from the live and
// carried entities, a written entity leaving with its chunk. Each kind's
// list is taken under its own lock alone, never above the mob lock.
// departure is a live entity its unloading chunk releases, with its save
// tag.
type departure struct {
	kind savedKind
	body any
	w    *world.World
	pos  world.ChunkPos
	tag  nbt.CompoundTag
	// boxed means the tag went into the unload write; only a boxed departure
	// whose chunk was written has left the world.
	boxed bool
	// riders are the mobs a departing boat or cart stepped off, nested under
	// its tag when they share its chunk's write.
	riders []*mobEntity
}

// sweepDepartingEntities removes every live non-mob entity in an unloaded
// chunk from its list and returns it with its save tag. The caller writes
// the tags beside the departing mobs and drops each entity only once its
// write lands; a failed save readds it for the next tick, as for mobs.
// Each list lock is taken alone, in the tick phase where nothing else is
// held.
func (s *Server) sweepDepartingEntities() []departure {
	var out []departure
	for _, k := range savedKinds {
		out = k.sweep(s, out)
	}
	return out
}

// liveEntityTags snapshots every live non-mob entity's save tag by world
// and chunk for the auto-save, each list under its own lock alone. An
// entity crossing a chunk border before the write is saved where seen and
// fixed by the next save.
func (s *Server) liveEntityTags() map[*world.World]map[world.ChunkPos][]nbt.Tag {
	tags := make(map[*world.World]map[world.ChunkPos][]nbt.Tag)
	for _, k := range savedKinds {
		k.collectTags(s, tags)
	}
	return tags
}

// liveEntityUUIDs collects every live non-mob entity's UUID. A wake skips
// saved entities in this set, so a failed save then reload never
// duplicates.
func (s *Server) liveEntityUUIDs() map[uuid.UUID]bool {
	known := make(map[uuid.UUID]bool)
	s.liveEntityUUIDsInto(known)
	return known
}

// liveEntityUUIDsInto adds every live non-mob UUID to known.
func (s *Server) liveEntityUUIDsInto(known map[uuid.UUID]bool) {
	s.scanLiveEntityUUIDs(&uuidScan{into: known})
}

// liveEntityUUID reports whether a live non-mob body has the UUID, asked of
// each kind's UUID index under its lock.
func (s *Server) liveEntityUUID(want uuid.UUID) bool {
	for _, k := range savedKinds {
		if k.hasLive(s, want) {
			return true
		}
	}
	return false
}

// scanLiveEntityUUIDs feeds every live non-mob UUID to sc, each kind under
// its own lock, until sc finds its UUID.
func (s *Server) scanLiveEntityUUIDs(sc *uuidScan) bool {
	for _, k := range savedKinds {
		if !k.scanUUIDs(s, sc) {
			return false
		}
	}
	return true
}

// summonDuplicate reports whether a live body already has the UUID, which
// vanilla's tryAddFreshEntityWithPassengers refuses the summon for.
// vanilla: SummonCommand.createEntity
func (s *Server) summonDuplicate(identity uuid.UUID) bool {
	return s.liveEntityUUID(identity)
}

// readd returns an unwritten departure to its list, after a failed save or
// for a chunk whose herd never woke.
func (s *Server) readd(d departure) { d.kind.readd(s, d.body) }

// savedKindCount is the number of savedKinds, the size of a wake's lists.
const savedKindCount = 19

// wakeResult is what one chunk's wake loaded, each kind registered after
// the mob lock.
type wakeResult struct {
	mobs   []*mobEntity
	bodies [savedKindCount][]any

	// teams are the bodies whose tag names a Team, joined once registered.
	teams []tagTeam
	// seats are the mobs a saved boat or cart nested, seated once both are
	// registered.
	seats     []vehicleSeat
	bodySeats []savedBodySeat
}

func (r *wakeResult) addBodySeat(body bodyRider, tag nbt.Compound) {
	if vehicle := entityUUIDFieldOf(tag, savedVehicleKey); vehicle != uuid.Nil {
		r.bodySeats = append(r.bodySeats, savedBodySeat{body: body, vehicle: vehicle})
	}
}

// vehicleSeat is a woken mob and the boat or cart it was saved riding; one
// of cart and boat is set.
type vehicleSeat struct {
	rider *mobEntity
	cart  *minecartEntity
	boat  *boatEntity
}

// add appends what another chunk's wake loaded, kind by kind.
func (r *wakeResult) add(o wakeResult) {
	r.mobs = append(r.mobs, o.mobs...)
	for i := range r.bodies {
		r.bodies[i] = append(r.bodies[i], o.bodies[i]...)
	}
	r.teams = append(r.teams, o.teams...)
	r.seats = append(r.seats, o.seats...)
	r.bodySeats = append(r.bodySeats, o.bodySeats...)
}

// wasWritten reports whether d's chunk was in the landed unload write,
// meaning d has left rather than waiting for a retry.
func wasWritten(d departure, written map[*world.World]map[world.ChunkPos]struct{}) bool {
	chunks, ok := written[d.w]
	if !ok {
		return false
	}
	_, ok = chunks[d.pos]
	return ok
}

// removeDeparture removes a written departure from every view.
func (s *Server) removeDeparture(d departure) {
	s.stopSeatRiding(d.body)
	s.broadcastWorld(d.w, protocol.IDPlayRemoveEntities,
		removeEntitiesPayload([]int32{d.kind.idOf(d.body)}))
}

// settleDepartures ends the tick's leavers: written ones are gone; the rest
// (failed save, unwoken chunk, mobs left out) return to their lists, since
// writing over an unwoken chunk would lose entities the herd cannot
// simulate.
func (s *Server) settleDepartures(departures []departure, written map[*world.World]map[world.ChunkPos]struct{}) {
	for _, d := range departures {
		if d.boxed && wasWritten(d, written) {
			s.removeDeparture(d)
			continue
		}
		s.readd(d)
	}
}

// registerWake registers and shows a wake's entities. Arrow and TNT owners
// and the vexes' summoners are resolved after the mobs are added, so a
// skeleton and its saved arrow, or an evoker and its vex, find each other
// in whatever order they load; the sweep reaches a vex that woke first and
// is still waiting for its evoker.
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
	for _, k := range wakeOrder {
		k.register(s, woken.bodies[k.slot()])
		if k == minecartSaved {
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

// wakeArrivalChunk wakes a crossing's arrival chunk and registers its
// contents: never walked, it may hold saved entities the arrival must not
// overwrite, and waking lists it for its file so the arrival saves with it.
// An already woken chunk is left alone.
func (s *Server) wakeArrivalChunk(dim *dimension, spot world.SpawnPos) {
	pos := world.ChunkPos{X: world.ChunkOf(float64(spot.X)), Z: world.ChunkOf(float64(spot.Z))}
	if woken, fresh := s.wakeChunkOnce(dim, pos); fresh {
		s.registerWake(woken)
	}
}

// wakeChunkOnce wakes a chunk the first time asked, false after. Non-mob
// UUIDs are read before the mob lock, as their locks are never taken above
// it; the herd's UUIDs and woken records under it.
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

// resolveOwner returns a saved owner UUID's entity ID, players then mobs; 0
// for a nil UUID or an owner not in the world (e.g. its chunk not woken).
func (s *Server) resolveOwner(identity uuid.UUID) int32 {
	if owner := s.relatedByUUID(identity); owner != nil {
		return owner.EntityID()
	}
	return 0
}
