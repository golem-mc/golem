package server

import (
	"maps"
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const (
	passengersKey = "Passengers"
	// savedVehicleKey marks a rider hoisted out of its vehicle's Passengers on
	// a chunk load, and a rider's saved compound until it is nested
	// back under its vehicle; it never reaches a command or a file.
	savedVehicleKey = "golem_vehicle"
	// seatDepthLimit bounds a walk up a ride chain.
	seatDepthLimit = 32
)

// ridingBodyKind reports whether a passenger can be loaded by the seat pass.
func ridingBodyKind(c nbt.CompoundTag, fromDisk bool) bool {
	id, _ := nbt.Get[nbt.String](c.Entries(), "id")
	switch registry.Qualify(string(id)) {
	case entity.FixtureBlockDisplay, entity.FixtureItemDisplay, entity.FixtureTextDisplay,
		entity.FixtureInteraction, entity.FixtureMarker, armorStandEntityID, mannequinEntityID,
		endCrystalEntityID:
		return true
	case itemEntityID, orbEntityID, tntEntityID, fallingEntityID, frameEntityID, glowFrameEntityID, cloudEntityID:
		// Summons get an identity before loading. A disk tag these kinds
		// cannot load stays with the vehicle as a carried passenger.
		_, hasUUID := entityUUIDOfTag(c)
		return !fromDisk || hasUUID
	}
	return false
}

// splitBodyRiders is compound without the shared riders of its
// Passengers (a copy when it has any), and those riders. A marker seats no
// one, so its Passengers are dropped.
// vanilla: Marker.canAddPassenger
// vanilla: EntityType.loadPassengersRecursive
func splitBodyRiders(compound nbt.Compound) (nbt.Compound, []nbt.Compound) {
	list, ok := nbt.Get[nbt.List](compound, passengersKey)
	if !ok {
		return compound, nil
	}
	if id, _ := nbt.Get[nbt.String](compound, "id"); registry.Qualify(string(id)) == entity.FixtureMarker {
		out := maps.Clone(compound)
		delete(out, passengersKey)
		return out, nil
	}
	var riders []nbt.Compound
	var rest []nbt.Tag
	for _, item := range list.Items {
		if c, ok := item.(nbt.CompoundTag); ok && ridingBodyKind(c, false) {
			riders = append(riders, c.Entries())
			continue
		}
		rest = append(rest, item)
	}
	if len(riders) == 0 {
		return compound, nil
	}
	out := maps.Clone(compound)
	if len(rest) == 0 {
		delete(out, passengersKey)
	} else {
		out[passengersKey] = nbt.List{Elem: list.Elem, Items: rest}
	}
	return out, riders
}

// hoistBodyRiders lifts the shared riders to the top level, each marked
// with its vehicle, so they wake as bodies of their own.
func hoistBodyRiders(tags []nbt.Tag) []nbt.Tag {
	var out []nbt.Tag
	for i, tag := range tags {
		var descendants []nbt.Tag
		var changed bool
		if c, ok := tag.(nbt.CompoundTag); ok {
			tag, changed = hoistBodyChildren(c, &descendants)
		}
		if out == nil && changed {
			out = slices.Clone(tags[:i])
			if out == nil {
				out = make([]nbt.Tag, 0, len(tags))
			}
		}
		if out != nil {
			out = append(out, tag)
			out = append(out, descendants...)
		}
	}
	if out == nil {
		return tags
	}
	return out
}

func hoistBodyChildren(c nbt.CompoundTag, out *[]nbt.Tag) (nbt.CompoundTag, bool) {
	id, ok := entityUUIDOfTag(c)
	list, listed := nbt.Get[nbt.List](c.Entries(), passengersKey)
	if !ok || !listed || len(list.Items) == 0 {
		return c, false
	}
	if kind, _ := nbt.Get[nbt.String](c.Entries(), "id"); registry.Qualify(string(kind)) == entity.FixtureMarker {
		c = nbt.Snapshot(c).(nbt.CompoundTag)
		c.Delete(passengersKey)
		return c, true
	}
	var items []nbt.Tag
	changed := false
	for i, item := range list.Items {
		r, compound := item.(nbt.CompoundTag)
		if compound {
			if ridingBodyKind(r, true) {
				r = nbt.Snapshot(r).(nbt.CompoundTag)
				kind, _ := nbt.Get[nbt.String](r.Entries(), "id")
				r.Set("id", nbt.String(registry.Qualify(string(kind))))
				r.Set(savedVehicleKey, nbt.UUIDToIntArray(id))
				slot := len(*out)
				*out = append(*out, r)
				child, _ := hoistBodyChildren(r, out)
				(*out)[slot] = child
				if !changed {
					items = slices.Clone(list.Items[:i])
					changed = true
				}
				continue
			}
			var updated bool
			item, updated = hoistBodyChildren(r, out)
			if !changed && updated {
				items = slices.Clone(list.Items[:i])
				changed = true
			}
		}
		if changed {
			items = append(items, item)
		}
	}
	if !changed {
		return c, false
	}
	c = nbt.Snapshot(c).(nbt.CompoundTag)
	if len(items) == 0 {
		c.Delete(passengersKey)
	} else {
		c.Set(passengersKey, nbt.List{Elem: list.Elem, Items: items})
	}
	return c, true
}

// nestBodyRiders puts each marked rider back under its vehicle's
// Passengers, as vanilla saves it, and drops the marker; one whose vehicle is
// not in the list stays top-level.
// vanilla: Entity.saveWithoutId
func nestBodyRiders(entities []nbt.Tag) []nbt.Tag {
	marked := false
	for _, t := range entities {
		if c, ok := t.(nbt.CompoundTag); ok {
			if _, has := c.Entries()[savedVehicleKey]; has {
				marked = true
				break
			}
		}
	}
	if !marked {
		return entities
	}
	present := make(map[uuid.UUID]bool, len(entities))
	var index func([]nbt.Tag)
	index = func(tags []nbt.Tag) {
		for _, t := range tags {
			if c, ok := t.(nbt.CompoundTag); ok {
				if id, ok := entityUUIDOfTag(c); ok {
					present[id] = true
				}
				if list, ok := nbt.Get[nbt.List](c.Entries(), passengersKey); ok {
					index(list.Items)
				}
			}
		}
	}
	index(entities)
	riders := make(map[uuid.UUID][]nbt.CompoundTag)
	var top []nbt.Tag
	for _, t := range entities {
		c, ok := t.(nbt.CompoundTag)
		if !ok {
			top = append(top, t)
			continue
		}
		raw, has := c.Entries()[savedVehicleKey]
		if !has {
			top = append(top, t)
			continue
		}
		c = nbt.Snapshot(c).(nbt.CompoundTag)
		c.Delete(savedVehicleKey)
		if arr, ok := raw.(nbt.IntArray); ok {
			if parent, ok := nbt.UUIDFromIntArray(arr); ok && present[parent] {
				riders[parent] = append(riders[parent], c)
				continue
			}
		}
		top = append(top, c)
	}
	var withRiders func(c nbt.CompoundTag) nbt.CompoundTag
	withRiders = func(c nbt.CompoundTag) nbt.CompoundTag {
		id, _ := entityUUIDOfTag(c)
		list, _ := nbt.Get[nbt.List](c.Entries(), passengersKey)
		attached := riders[id]
		delete(riders, id)
		var items []nbt.Tag
		for i, item := range list.Items {
			if child, ok := item.(nbt.CompoundTag); ok {
				n := len(riders)
				item = withRiders(child)
				if items == nil && len(riders) != n {
					items = make([]nbt.Tag, i, len(list.Items)+len(attached))
					copy(items, list.Items[:i])
				}
			}
			if items != nil {
				items = append(items, item)
			}
		}
		if len(attached) == 0 && items == nil {
			return c
		}
		if items == nil {
			items = slices.Clone(list.Items)
		}
		for _, r := range attached {
			items = append(items, withRiders(r))
		}
		c = nbt.Snapshot(c).(nbt.CompoundTag)
		c.Set(passengersKey, nbt.List{Elem: nbt.TypeCompound, Items: items})
		return c
	}
	for i, t := range top {
		if c, ok := t.(nbt.CompoundTag); ok {
			top[i] = withRiders(c)
		}
	}
	return top
}

// standBodyRiders loads shared passengers in a summon with fresh IDs
// for any omitted UUIDs and the root vehicle's position throughout the tree.
// vanilla: SummonCommand.createEntity, EntityType.loadEntityRecursive
func (s *Server) standBodyRiders(w *world.World, vehicle uuid.UUID, x, y, z float64, riders []nbt.Compound) {
	if len(riders) == 0 {
		return
	}
	var tags []nbt.Tag
	var collect func(uuid.UUID, []nbt.Compound)
	known := s.liveEntityUUIDs()
	collect = func(parent uuid.UUID, riders []nbt.Compound) {
		for _, raw := range riders {
			tag, nested := splitBodyRiders(raw)
			id, _ := nbt.Get[nbt.String](tag, "id")
			tag = summonTag(tag, registry.Qualify(string(id)), x, y, z)
			identity, _ := entityUUIDOfTag(tag)
			if known[identity] {
				continue
			}
			tag[savedVehicleKey] = nbt.UUIDToIntArray(parent)
			tags = append(tags, tag)
			collect(identity, nested)
		}
	}
	collect(vehicle, riders)
	s.mobsMu.Lock()
	h := s.herdOf(w)
	woken := h.standUp(entity.ChunkAt(x, z), tags, s, known, false, false)
	s.mobsMu.Unlock()
	s.registerWake(woken)
}

// seatVehicle is a vehicle and its point for the rider being placed.
type seatVehicle struct {
	id      int32
	ref     any
	x, y, z float64
}

// seatPoint mirrors vanilla's Entity.getPassengerRidingPosition.
func (s *Server) seatPoint(w *world.World, identity uuid.UUID, index, count int) (seatVehicle, bool) {
	return s.seatPoints(w, identity, index, count, nil)
}

func seatPointsAt(index int, riders []*bodyMount, at func(int) seatVehicle) seatVehicle {
	if len(riders) == 0 {
		return at(index)
	}
	for i, r := range riders {
		if _, ok := r.body.(*itemEntity); ok {
			r.itemSeat = at(i)
		}
	}
	return seatVehicle{}
}

func boatSeatPointsAt(ref *boatEntity, index, count int, riders []*bodyMount) seatVehicle {
	base := len(ref.passengers)
	return seatPointsAt(index, riders, func(i int) seatVehicle {
		x, y, z := entity.BoatSeat(ref.kind, base+count, base+i, false, ref.boat.X, ref.boat.Y, ref.boat.Z, ref.boat.Yaw)
		return seatVehicle{ref.boat.ID, ref, x, y, z}
	})
}

func (s *Server) seatPoints(w *world.World, identity uuid.UUID, index, count int, riders []*bodyMount) (seatVehicle, bool) {
	dim := s.dimensionOfWorld(w)
	// Keep riders seated until the mob tick sends the corpse's removal.
	// vanilla: LivingEntity.tickDeath, Entity.setRemoved
	s.mobsMu.Lock()
	if ent, _ := s.mobOrCorpseByUUIDLocked(identity, dim); ent != nil && ent.w == w {
		v := seatPointsAt(index, riders, func(i int) seatVehicle {
			x, y, z := entity.PassengerPoint(ent.mob, i)
			return seatVehicle{ent.mob.ID, ent, x, y, z}
		})
		s.mobsMu.Unlock()
		return v, true
	}
	s.mobsMu.Unlock()
	s.boatsMu.Lock()
	if ref, ok := s.boatChunks.ByUUID(identity); ok && ref.w == w && !ref.boat.Dead {
		v := boatSeatPointsAt(ref, index, count, riders)
		s.boatsMu.Unlock()
		return v, true
	}
	s.boatsMu.Unlock()
	s.minecartsMu.Lock()
	if ref, ok := s.minecartChunks.ByUUID(identity); ok && ref.w == w && !ref.cart.Dead {
		v := seatVehicle{ref.cart.ID, ref, ref.cart.X, ref.cart.Y + entity.MinecartSeatY, ref.cart.Z}
		s.minecartsMu.Unlock()
		return seatPointsAt(index, riders, func(int) seatVehicle { return v }), true
	}
	s.minecartsMu.Unlock()
	// Terrain may unload before the entity sweep, especially while frozen.
	// Keep the seat linked until its vehicle leaves the live entity index.
	queryID := identity
	q := newEntityQuery(&command.EntityQuery{UUID: &queryID, Dimension: dim.name})
	q.includeUnloaded = true
	for _, e := range (worldScope{srv: s}).query(q) {
		snap, ok := e.(*entitySnapshot)
		if !ok {
			continue
		}
		if ent, ok := snap.ref.(*mobEntity); ok {
			s.mobsMu.Lock()
			v := seatPointsAt(index, riders, func(i int) seatVehicle {
				x, y, z := entity.PassengerPoint(ent.mob, i)
				return seatVehicle{snap.id, ent, x, y, z}
			})
			s.mobsMu.Unlock()
			return v, true
		}
		v := seatVehicle{snap.id, snap.ref, snap.pos.X, s.bodySeatY(snap), snap.pos.Z}
		return seatPointsAt(index, riders, func(int) seatVehicle { return v }), true
	}
	return seatVehicle{}, false
}

// bodySeatY is the height of a fixture's or other non-mob body's passenger
// point: an interaction's feet while it has its default size, otherwise the
// box top.
// vanilla: Entity.getPassengerRidingPosition
func (s *Server) bodySeatY(snap *entitySnapshot) float64 {
	if ref, ok := snap.ref.(*fixtureEntity); ok {
		s.fixturesMu.Lock()
		defer s.fixturesMu.Unlock()
		return entity.FixturePassengerY(ref.kind, ref.tag, snap.box[1])
	}
	return snap.box[4]
}

// appendSeatedBaseIDs adds the passengers a body's own seating holds before
// the fixture riders in a Set Passengers list.
func (s *Server) appendSeatedBaseIDs(ids []int32, identity uuid.UUID, ref any) []int32 {
	switch ref := ref.(type) {
	case *mobEntity:
		s.mobsMu.Lock()
		defer s.mobsMu.Unlock()
		return ref.mob.AppendPassengerIDs(ids)
	case *fixtureEntity:
		s.fixturesMu.Lock()
		defer s.fixturesMu.Unlock()
		ids = appendCushionRiderIDs(ids, ref)
		for _, m := range ref.mobRiders {
			ids = append(ids, m.mob.ID)
		}
		return ids
	case *boatEntity:
		s.boatsMu.Lock()
		defer s.boatsMu.Unlock()
		return ref.appendPassengerIDs(ids)
	case *minecartEntity:
		s.minecartsMu.Lock()
		defer s.minecartsMu.Unlock()
		return ref.appendPassengerIDs(ids)
	}
	return s.appendHostedMobIDs(ids, identity)
}

// appendHostedMobIDs adds the mobs seated on a body that has no seating of its own.
func (s *Server) appendHostedMobIDs(ids []int32, identity uuid.UUID) []int32 {
	s.fixturesMu.Lock()
	host := s.seatHosts[identity]
	var mobs []*mobEntity
	if host != nil {
		mobs = slices.Clone(host.mobRiders)
	}
	s.fixturesMu.Unlock()
	s.mobsMu.Lock()
	for _, m := range mobs {
		ids = append(ids, m.mob.ID)
	}
	s.mobsMu.Unlock()
	return ids
}

// seatGroup is one vehicle with its shared riders in boarding order.
type seatGroup struct {
	vehicle uuid.UUID
	id      int32
	w       *world.World
	ref     any
	riders  []*bodyMount
	placed  int
}

type seatRider struct {
	*bodyMount
	depth int
}

// Each pass owns its scratch through the last send, including command-triggered passes.
type seatScratch struct {
	riders     []seatRider
	carriers   []*fixtureEntity
	groups     []seatGroup
	parent     map[uuid.UUID]uuid.UUID
	byVehicle  map[uuid.UUID]int
	itemGroups [][]*bodyMount
	ids        []int32
}

var seatScratchPool = sync.Pool{New: func() any {
	return &seatScratch{
		parent:    make(map[uuid.UUID]uuid.UUID),
		byVehicle: make(map[uuid.UUID]int),
	}
}}

func (b *seatScratch) addGroup(g seatGroup) int {
	i := len(b.groups)
	if i == cap(b.groups) {
		b.groups = append(b.groups, g)
	} else {
		// A slot outside the current length can still hold a rider buffer.
		b.groups = b.groups[:i+1]
		g.riders = b.groups[i].riders
		b.groups[i] = g
	}
	b.byVehicle[g.vehicle] = i
	return i
}

func (b *seatScratch) release() {
	clear(b.riders)
	clear(b.carriers)
	for i := range b.groups {
		riders := b.groups[i].riders
		clear(riders)
		b.groups[i] = seatGroup{riders: riders[:0]}
	}
	b.riders = b.riders[:0]
	b.carriers = b.carriers[:0]
	b.groups = b.groups[:0]
	b.ids = b.ids[:0]
	clear(b.parent)
	clear(b.byVehicle)
	clear(b.itemGroups)
	b.itemGroups = b.itemGroups[:0]
	seatScratchPool.Put(b)
}

func (s *Server) snapshotItemSeats(groups [][]*bodyMount) {
	for _, riders := range groups {
		if len(riders) == 0 {
			continue
		}
		first := riders[0]
		if _, ok := s.seatPoints(first.w, first.vehicle, 0, len(riders), riders); !ok {
			for _, r := range riders {
				r.itemSeat = seatVehicle{}
			}
		}
	}
}

// tickSeats places every shared rider and mob seated on a fixture, and
// tells clients each vehicle's passenger list that changed. A rider whose
// vehicle is gone is let go where it stands.
// vanilla: Entity.rideTick, Entity.positionRider, Entity.remove (ejectPassengers)
func (s *Server) tickSeats() {
	var scratch *seatScratch
	s.fixturesMu.Lock()
	if len(s.bodyMounts) > 0 || len(s.seatHosts) > 0 {
		scratch = seatScratchPool.Get().(*seatScratch)
	}
	for _, m := range s.bodyMounts {
		scratch.riders = append(scratch.riders, seatRider{bodyMount: m})
	}
	for _, ent := range s.fixtures {
		if ent.dead || len(ent.mobRiders) == 0 {
			continue
		}
		if scratch == nil {
			scratch = seatScratchPool.Get().(*seatScratch)
		}
		scratch.carriers = append(scratch.carriers, ent)
	}
	for _, host := range s.seatHosts {
		scratch.carriers = append(scratch.carriers, host)
	}
	s.fixturesMu.Unlock()
	if scratch == nil {
		return
	}
	defer scratch.release()
	riders := scratch.riders

	// A rider whose vehicle rides too waits for it to be placed.
	for _, r := range riders {
		scratch.parent[r.rider] = r.vehicle
		i, grouped := scratch.byVehicle[r.vehicle]
		if !grouped {
			i = scratch.addGroup(seatGroup{vehicle: r.vehicle, w: r.w})
		}
		scratch.groups[i].riders = append(scratch.groups[i].riders, r.bodyMount)
	}
	for i := range riders {
		for at := riders[i].vehicle; riders[i].depth < seatDepthLimit; riders[i].depth++ {
			next, ok := scratch.parent[at]
			if !ok {
				break
			}
			at = next
		}
	}
	slices.SortStableFunc(riders, func(a, b seatRider) int { return a.depth - b.depth })

	for _, r := range riders {
		g := &scratch.groups[scratch.byVehicle[r.vehicle]]
		v, ok := s.seatPoint(r.w, r.vehicle, g.placed, len(g.riders))
		if !ok {
			s.unlinkBodyRider(r.bodyMount)
			continue
		}
		if !r.place(v.x, v.y, v.z) {
			s.releaseBodyRider(r.bodyMount)
			continue
		}
		g.id, g.ref = v.id, v.ref
		g.placed++
	}
	for _, f := range scratch.carriers {
		s.placeMobRiders(f)
		if _, ok := scratch.byVehicle[f.uuid]; !ok {
			scratch.addGroup(seatGroup{vehicle: f.uuid, id: f.id, w: f.w, ref: f})
		}
	}
	for i := range scratch.groups {
		if g := &scratch.groups[i]; g.id != 0 {
			scratch.ids = s.tellSeats(g, scratch.ids[:0])
		}
	}
}

// placeMobRiders seats each mob on f at its top, letting go of one that has
// died or left.
func (s *Server) placeMobRiders(f *fixtureEntity) {
	s.fixturesMu.Lock()
	riders := slices.Clone(f.mobRiders)
	s.fixturesMu.Unlock()
	x, y, z, found := s.hostPoint(f)
	w := f.w
	var gone []*mobEntity
	s.mobsMu.Lock()
	for _, ent := range riders {
		if !found || !ent.mob.Alive() || ent.mob.Discarded() || ent.fixtureSeat != f || ent.w != w {
			gone = append(gone, ent)
			continue
		}
		ent.mob.SetPos(entity.FixtureMobSeat(ent.mob, x, y, z))
		ent.mob.FallDistance = 0
	}
	s.mobsMu.Unlock()
	for _, ent := range gone {
		s.releaseMobFromFixture(ent, f, false)
	}
}

// hostPoint is the passenger point of the body a seat host stands for,
// found false when the body is gone. A host without a kind stands for an
// armor stand or a mannequin; the point is the top of its box.
// vanilla: Entity.getPassengerRidingPosition
func (s *Server) hostPoint(f *fixtureEntity) (x, y, z float64, found bool) {
	if f.kind != "" {
		s.fixturesMu.Lock()
		defer s.fixturesMu.Unlock()
		return f.x, entity.FixturePassengerY(f.kind, f.tag, f.y), f.z, true
	}
	v, ok := s.seatPoint(f.w, f.uuid, 0, 1)
	if !ok {
		return 0, 0, 0, false
	}
	s.fixturesMu.Lock()
	f.x, f.y, f.z, f.id = v.x, v.y, v.z, v.id
	s.fixturesMu.Unlock()
	return v.x, v.y, v.z, true
}

// seatHostOf is the host that carries the mobs seated on a body with no
// seating of its own (armor stand, mannequin, item, TNT, crystal, ...), made when the body has none.
func (s *Server) seatHostOf(vehicle *entitySnapshot, w *world.World) *fixtureEntity {
	s.fixturesMu.Lock()
	defer s.fixturesMu.Unlock()
	f := s.seatHosts[vehicle.uuid]
	if f == nil {
		f = &fixtureEntity{id: vehicle.id, w: w, uuid: vehicle.uuid}
		if s.seatHosts == nil {
			s.seatHosts = map[uuid.UUID]*fixtureEntity{}
		}
		s.seatHosts[f.uuid] = f
	}
	return f
}

// dropEmptyHost forgets a host that carries no mob.
func (s *Server) dropEmptyHost(f *fixtureEntity) {
	s.fixturesMu.Lock()
	if f.kind == "" && len(f.mobRiders) == 0 {
		delete(s.seatHosts, f.uuid)
	}
	s.fixturesMu.Unlock()
}

// tellSeats sends the vehicle's Set Passengers when the list differs from
// the one clients last had.
func (s *Server) tellSeats(g *seatGroup, scratch []int32) []int32 {
	ids := s.appendSeatedBaseIDs(scratch, g.vehicle, g.ref)
	base := len(ids)
	s.fixturesMu.Lock()
	g.riders = slices.DeleteFunc(g.riders, func(r *bodyMount) bool {
		return r.body.riderSeat().mount.Load() != r
	})
	for _, r := range g.riders {
		ids = append(ids, r.id)
	}
	var told []int32
	if len(g.riders) > 0 && g.riders[0].vehicleID == g.id {
		told = g.riders[0].seatList
	} else if f, ok := g.ref.(*fixtureEntity); ok {
		told = f.seatedIDs
	}
	same := slices.Equal(told, ids)
	if same {
		s.fixturesMu.Unlock()
		return ids
	}
	// The published list and packet outlive this pass's scratch.
	published := slices.Clone(ids)
	packet := outbound{id: protocol.IDPlaySetPassengers, data: setPassengersPayload(g.id, published)}
	for _, r := range g.riders {
		r.vehicleID, r.vehicleRef, r.seatList = g.id, g.ref, published
		r.packet.Store(&packet)
	}
	if f, ok := g.ref.(*fixtureEntity); ok {
		f.seatedIDs = published
	} else if vehicle, ok := g.ref.(bodyRider); ok {
		vehicle.riderSeat().passengers.Store(&packet)
	}
	s.fixturesMu.Unlock()
	if ent, ok := g.ref.(*mobEntity); ok {
		s.setMobRiderIDs(ent, published[base:])
	}
	s.broadcastWorld(g.w, packet.id, packet.data)
	return ids
}

func (s *Server) setMobRiderIDs(ent *mobEntity, ids []int32) {
	s.mobsMu.Lock()
	ent.extraRiderIDs = ids
	s.mobsMu.Unlock()
}

// bodyRiderIDs are the shared riders of the body with the entity ID.
func (s *Server) bodyRiderIDs(vehicleID int32) []int32 {
	if s.ridingBodies.Load() == 0 {
		return nil
	}
	s.fixturesMu.Lock()
	defer s.fixturesMu.Unlock()
	var ids []int32
	for _, m := range s.bodyMounts {
		if m.vehicleID == vehicleID {
			ids = append(ids, m.id)
		}
	}
	return ids
}

// releaseBodyRider leaves the passenger in place and updates its vehicle.
// vanilla: Entity.stopRiding
func (s *Server) releaseBodyRider(m *bodyMount) {
	if !s.unlinkBodyRider(m) {
		return
	}
	s.fixturesMu.Lock()
	g := seatGroup{vehicle: m.vehicle, id: m.vehicleID, w: m.w, ref: m.vehicleRef}
	s.fixturesMu.Unlock()
	if g.ref != nil {
		s.tellBodyDeparture(g)
	}
}

func (s *Server) stopSeatRiding(ref any) {
	if body, ok := ref.(bodyRider); ok {
		if m := body.riderSeat().mount.Load(); m != nil {
			s.releaseBodyRider(m)
		}
	}
}

func (s *Server) tellBodyDeparture(g seatGroup) {
	g.riders = s.bodyMountsOn(g.vehicle, nil)
	if len(g.riders) > 0 {
		s.tellSeats(&g, nil)
		return
	}
	if f, ok := g.ref.(*fixtureEntity); ok {
		s.fixturesMu.Lock()
		f.seatedIDs = nil
		s.fixturesMu.Unlock()
	}
	if ent, ok := g.ref.(*mobEntity); ok {
		s.setMobRiderIDs(ent, nil)
	}
	base := s.appendSeatedBaseIDs(nil, g.vehicle, g.ref)
	packet := outbound{id: protocol.IDPlaySetPassengers, data: setPassengersPayload(g.id, base)}
	if vehicle, ok := g.ref.(bodyRider); ok {
		vehicle.riderSeat().passengers.Store(nil)
	}
	s.broadcastWorld(g.w, packet.id, packet.data)
}

func (s *Server) seatParent(identity uuid.UUID) uuid.UUID {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	if mount := s.bodyMountsByRider[identity]; mount != nil {
		return mount.vehicle
	}
	if m, _ := s.mobByUUIDLocked(identity, nil); m != nil {
		if m.fixtureSeat != nil {
			return m.fixtureSeat.uuid
		}
		if m.vehicle != nil {
			return m.vehicle.uuid
		}
		if m.cart != nil {
			return m.cart.uuid
		}
		if v := m.mob.Vehicle; v != nil {
			if ent := s.herdOf(m.w).book[v]; ent != nil {
				return ent.uuid
			}
		}
	}
	return uuid.Nil
}

// seatChainHas reports whether the ride chain above start passes through
// target, start itself counting.
// vanilla: Entity.getSelfAndPassengers
func (s *Server) seatChainHas(start, target uuid.UUID) bool {
	for i := 0; i < seatDepthLimit && start != uuid.Nil; i++ {
		if start == target {
			return true
		}
		start = s.seatParent(start)
	}
	return false
}

// seatedOn is the body a fixture or a mob on a fixture rides, as a command
// entity.
func (s *Server) seatedOn(ref any) (command.Entity, bool) {
	var w *world.World
	var identity uuid.UUID
	switch ref := ref.(type) {
	case bodyRider:
		if m := ref.riderSeat().mount.Load(); m != nil {
			w, identity = m.w, m.vehicle
		}
	case *mobEntity:
		s.mobsMu.Lock()
		if f := ref.fixtureSeat; f != nil {
			w, identity = ref.w, f.uuid
		}
		s.mobsMu.Unlock()
	}
	if identity == uuid.Nil {
		return nil, false
	}
	if e := s.bodyMountSnapshot(w, identity); e != nil {
		return e, true
	}
	return nil, false
}

// seatedPassengers are the shared riders and the mobs sitting on a fixture.
func (s *Server) seatedPassengers(e *entitySnapshot) []command.Entity {
	var out []command.Entity
	if s.ridingBodies.Load() > 0 {
		for _, m := range s.bodyMountsOn(e.uuid, nil) {
			if snap := s.bodyMountSnapshot(m.w, m.rider); snap != nil && snap.ref == m.body {
				out = append(out, snap)
			}
		}
	}
	var mobs []*mobEntity
	s.fixturesMu.Lock()
	if f, ok := e.ref.(*fixtureEntity); ok {
		mobs = slices.Clone(f.mobRiders)
	} else if host := s.seatHosts[e.uuid]; host != nil {
		mobs = slices.Clone(host.mobRiders)
	}
	s.fixturesMu.Unlock()
	if len(mobs) > 0 {
		s.mobsMu.Lock()
		for _, m := range mobs {
			if snap := s.mobSnapshot(m, e.dim, nil); snap != nil {
				out = append(out, snap)
			}
		}
		s.mobsMu.Unlock()
	}
	return out
}

// putBodyRiders adds shared passengers and mobs hosted by the body to
// its saved compound. vanilla: Entity.saveWithoutId
func (s *Server) putBodyRiders(tag nbt.CompoundTag, identity uuid.UUID) {
	var mobs []*mobEntity
	s.fixturesMu.Lock()
	if host := s.seatHosts[identity]; host != nil {
		mobs = slices.Clone(host.mobRiders)
	}
	s.fixturesMu.Unlock()
	var nested []nbt.Tag
	if s.ridingBodies.Load() > 0 {
		for _, m := range s.bodyMountsOn(identity, nil) {
			if saved := m.save(); saved != nil {
				s.putBodyRiders(saved, m.rider)
				nested = append(nested, saved)
			}
		}
	}
	if len(mobs) > 0 {
		s.mobsMu.Lock()
		for _, m := range mobs {
			nested = append(nested, mobPassengerTag(m, nil, commandEntityTag))
		}
		s.mobsMu.Unlock()
	}
	if len(nested) == 0 {
		return
	}
	list, _ := nbt.Get[nbt.List](tag.Entries(), passengersKey)
	tag.Set(passengersKey, nbt.List{Elem: nbt.TypeCompound, Items: slices.Concat(list.Items, nested)})
}

// startBodyRiding seats a shared rider without allowing ride cycles.
// vanilla: Entity.startRiding
func (s *Server) startBodyRiding(rider *entitySnapshot, body bodyRider, vehicle *entitySnapshot) bool {
	if f, ok := body.(*fixtureEntity); ok && f.kind == entity.FixtureCushion {
		return false
	}
	if f, ok := vehicle.ref.(*fixtureEntity); ok && f.kind == entity.FixtureMarker {
		return false
	}
	if s.seatChainHas(vehicle.uuid, rider.uuid) || s.linkBodyRider(body, vehicle.uuid, vehicle.id) == nil {
		return false
	}
	s.tickSeats()
	return true
}

// dismountSeat finds the living rider's standing spot using the vehicle's dismount rules.
// vanilla: LivingEntity.dismountVehicle
func (e *entitySnapshot) dismountSeat() {
	s := e.srv
	switch e.ref.(type) {
	case *armorStandEntity, *mannequinEntity:
	default:
		s.stopSeatRiding(e.ref)
		return
	}
	vehicle, _ := e.Vehicle()
	s.stopSeatRiding(e.ref)
	v, ok := vehicle.(*entitySnapshot)
	if !ok {
		return
	}
	dims := rules.PlayerDimensions{Width: e.box[3] - e.box[0], Height: e.box[4] - e.box[1]}
	poses := []rules.DismountPose{{Dims: dims}}
	w := s.findDimension(e.dim).w
	pos := player.Position{X: v.pos.X, Y: v.box[4], Z: v.pos.Z}
	switch ref := v.ref.(type) {
	case *mobEntity:
		s.mobsMu.Lock()
		pos = entity.DismountSpot(w, ref.mob, e.pos.Yaw, dims.Width, dims.Height, poses)
		s.mobsMu.Unlock()
	case *boatEntity:
		pos.X, pos.Y, pos.Z = rules.BoatDismountSpot(w, v.pos.X, v.pos.Y, v.pos.Z, e.pos.Yaw, poses)
	case *minecartEntity:
		s.minecartsMu.Lock()
		dx, dz := ref.cart.MotionDir()
		s.minecartsMu.Unlock()
		pos.X, pos.Y, pos.Z = rules.MinecartDismountSpot(w, v.pos.X, v.pos.Y, v.pos.Z, dx, dz, poses)
	}
	pos.Yaw, pos.Pitch = e.pos.Yaw, e.pos.Pitch
	switch ref := e.ref.(type) {
	case *armorStandEntity:
		s.teleportArmorStand(ref, pos, "dismount", false)
	case *mannequinEntity:
		s.teleportMannequin(ref, command.Move{Pos: pos}, "dismount")
	}
}

// mountMobOnFixture seats a mob on a fixture ignoring the mob's own rules, as
// /ride mount does, dropping its leash first.
// vanilla: Entity.startRiding, Mob.startRiding
func (s *Server) mountMobOnFixture(ent *mobEntity, f *fixtureEntity) bool {
	s.mobsMu.Lock()
	if ent.seated() || !ent.mob.Alive() || len(ent.mob.Passengers) > 0 {
		s.mobsMu.Unlock()
		s.dropEmptyHost(f)
		return false
	}
	s.mobsMu.Unlock()
	s.fixturesMu.Lock()
	if f.dead || f.w != ent.w || f.kind == entity.FixtureCushion || f.kind == entity.FixtureMarker || f.kind == entity.FixtureOminousItemSpawner {
		s.fixturesMu.Unlock()
		s.dropEmptyHost(f)
		return false
	}
	s.fixturesMu.Unlock()
	x, y, z, found := s.hostPoint(f)
	if !found {
		s.dropEmptyHost(f)
		return false
	}
	s.fixturesMu.Lock()
	f.mobRiders = append(f.mobRiders, ent)
	identity, w := f.uuid, f.w
	s.fixturesMu.Unlock()

	var (
		drop    mobLeashDrop
		dropped bool
	)
	s.mobsMu.Lock()
	m := ent.mob
	ent.fixtureSeat = f
	m.Carrier = identity
	m.StartRiding()
	if holder := m.RemoveLeash(); holder != 0 {
		drop = mobLeashDrop{w: ent.w, mobID: m.ID, holder: holder, x: m.X, y: m.Y, z: m.Z}
		dropped = true
	}
	m.SetPos(entity.FixtureMobSeat(m, x, y, z))
	s.mobsMu.Unlock()
	if dropped {
		s.finishLeashDrop(drop, true)
	}
	s.gameEvent(w, rules.GameEventEntityMount, x, y, z, rules.GameEventContext{Mob: ent.uuid})
	s.tickSeats()
	return true
}

// mobLeftItsFixture lets a mob go of the fixture it sits on.
// vanilla: Entity.stopRiding
func (s *Server) mobLeftItsFixture(ent *mobEntity) {
	s.mobsMu.Lock()
	f := ent.fixtureSeat
	s.mobsMu.Unlock()
	if f != nil {
		s.releaseMobFromFixture(ent, f, true)
	}
}

func (s *Server) releaseMobFromFixture(ent *mobEntity, f *fixtureEntity, tell bool) {
	s.fixturesMu.Lock()
	f.mobRiders = slices.DeleteFunc(f.mobRiders, func(m *mobEntity) bool { return m == ent })
	x, y, z, w := f.x, f.y, f.z, f.w
	s.fixturesMu.Unlock()
	defer s.dropEmptyHost(f)
	s.mobsMu.Lock()
	if ent.fixtureSeat == f {
		ent.fixtureSeat = nil
		ent.mob.RidesVehicle = false
		ent.mob.Carrier = uuid.Nil
	}
	s.mobsMu.Unlock()
	if tell {
		s.gameEvent(w, rules.GameEventEntityDismount, x, y, z, rules.GameEventContext{Mob: ent.uuid})
		g := &seatGroup{vehicle: f.uuid, id: f.id, w: w, ref: f}
		g.riders = s.bodyMountsOn(f.uuid, nil)
		s.tellSeats(g, nil)
	}
}
