package server

import (
	"maps"
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// Nonliving riders follow their vehicles by UUID. The seat pass places
// them at their passenger points and publishes changes to passenger lists.

const (
	passengersKey = "Passengers"
	// savedVehicleKey marks a rider hoisted out of its vehicle's Passengers on
	// a chunk load, and a fixture rider's saved compound until it is nested
	// back under its vehicle; it never reaches a command or a file.
	savedVehicleKey = "golem_vehicle"
	// seatDepthLimit bounds a walk up a ride chain.
	seatDepthLimit = 32
)

// ridingBodyKind reports whether a saved compound is a nonliving rider.
func ridingBodyKind(c nbt.Compound) bool {
	id, _ := nbt.Get[nbt.String](c, "id")
	switch registry.Qualify(string(id)) {
	case entity.FixtureBlockDisplay, entity.FixtureItemDisplay, entity.FixtureTextDisplay,
		entity.FixtureInteraction, entity.FixtureMarker,
		itemEntityID, orbEntityID, tntEntityID, fallingEntityID, frameEntityID,
		glowFrameEntityID, endCrystalEntityID, cloudEntityID:
		return true
	}
	return false
}

// splitBodyRiders is compound without the nonliving riders of its
// Passengers (a copy when it has any), and those riders. A marker seats no
// one, so its Passengers are dropped.
// vanilla: Marker.canAddPassenger
// vanilla: EntityType.loadPassengersRecursive
func splitBodyRiders(compound nbt.Compound) (nbt.Compound, []nbt.Compound) {
	list, ok := nbt.Get[nbt.List](compound, passengersKey)
	if !ok {
		return compound, nil
	}
	if id, _ := nbt.Get[nbt.String](compound, "id"); string(id) == entity.FixtureMarker {
		out := maps.Clone(compound)
		delete(out, passengersKey)
		return out, nil
	}
	var riders []nbt.Compound
	var rest []nbt.Tag
	for _, item := range list.Items {
		if c, ok := item.(nbt.CompoundTag); ok && ridingBodyKind(c.Entries()) {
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

// hoistBodyRiders lifts nonliving passengers into the wake's top-level list,
// marking them with the UUID of their vehicle.
func hoistBodyRiders(tags []nbt.Tag) []nbt.Tag {
	var out []nbt.Tag
	for i, tag := range tags {
		root, riders := hoistBodyTag(tag)
		if out == nil && (root != nil || len(riders) > 0) {
			out = slices.Clone(tags[:i])
		}
		if out != nil {
			if root != nil {
				tag = root
			}
			out = append(out, tag)
			out = append(out, riders...)
		}
	}
	if out == nil {
		return tags
	}
	return out
}

// hoistBodyTag returns a replacement vehicle tag only when its saved
// passengers changed. Its other passengers can themselves be vehicles.
func hoistBodyTag(tag nbt.Tag) (nbt.Compound, []nbt.Tag) {
	c, ok := tag.(nbt.CompoundTag)
	if !ok {
		return nil, nil
	}
	compound := c.Entries()
	if _, ok := nbt.Get[nbt.List](compound, passengersKey); !ok {
		return nil, nil
	}
	id, _ := nbt.Get[nbt.String](compound, "id")
	if registry.Qualify(string(id)) == entity.FixtureMarker {
		root := maps.Clone(compound)
		delete(root, passengersKey)
		return root, nil
	}
	identity, has := entityUUIDOfTag(compound)
	if !has {
		return nil, nil
	}
	root, direct := splitBodyRiders(compound)
	var replacement nbt.Compound
	var riders []nbt.Tag
	if len(direct) > 0 {
		replacement = root
		for _, raw := range direct {
			rider := maps.Clone(raw)
			id, _ := nbt.Get[nbt.String](rider, "id")
			rider["id"] = nbt.String(registry.Qualify(string(id)))
			rider[savedVehicleKey] = nbt.UUIDToIntArray(identity)
			rest, nested := hoistBodyTag(rider)
			if rest != nil {
				rider = rest
			}
			riders = append(riders, rider)
			riders = append(riders, nested...)
		}
	}
	if list, ok := nbt.Get[nbt.List](root, passengersKey); ok {
		var items []nbt.Tag
		for i, passenger := range list.Items {
			rest, nested := hoistBodyTag(passenger)
			riders = append(riders, nested...)
			if rest != nil {
				if items == nil {
					items = slices.Clone(list.Items)
				}
				items[i] = rest
			}
		}
		if items != nil {
			if replacement == nil {
				replacement = maps.Clone(root)
			}
			replacement[passengersKey] = nbt.List{Elem: list.Elem, Items: items}
		}
	}
	return replacement, riders
}

// nestBodyRiders puts each marked body rider back under its vehicle's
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
	var visit func(nbt.Tag)
	visit = func(t nbt.Tag) {
		if c, ok := t.(nbt.CompoundTag); ok {
			if id, ok := entityUUIDOfTag(c); ok {
				present[id] = true
			}
			list, _ := nbt.Get[nbt.List](c.Entries(), passengersKey)
			for _, passenger := range list.Items {
				visit(passenger)
			}
		}
	}
	for _, t := range entities {
		visit(t)
	}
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
		if len(list.Items) == 0 && len(riders[id]) == 0 {
			return c
		}
		items := slices.Clone(list.Items)
		children := riders[id]
		delete(riders, id)
		for i, item := range items {
			if child, ok := item.(nbt.CompoundTag); ok {
				items[i] = withRiders(child)
			}
		}
		for _, r := range children {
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

// standBodyRiders loads the nonliving passengers in a summon with fresh IDs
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

// seatVehicle is a body a fixture can ride, with its passenger point.
type seatVehicle struct {
	id      int32
	ref     any
	x, y, z float64
}

// seatPoint finds the body with the identity in w's dimension and the point
// its passengers are attached at: a mob's own attachment, otherwise the top
// of its box; a boat and a cart have their seat. vanilla: Entity.getPassengerRidingPosition
func (s *Server) seatPoint(w *world.World, identity uuid.UUID) (seatVehicle, bool) {
	dim := s.dimensionOfWorld(w)
	// A mob is the common vehicle: find it by its index, not a world query.
	s.mobsMu.Lock()
	if ent, _ := s.mobByUUIDLocked(identity, dim); ent != nil && ent.w == w {
		x, y, z := entity.PassengerPoint(ent.mob)
		id := ent.mob.ID
		s.mobsMu.Unlock()
		return seatVehicle{id, ent, x, y, z}, true
	}
	s.mobsMu.Unlock()
	// Only the world query needs a heap copy of the UUID.
	queryID := identity
	for _, e := range (worldScope{srv: s}).Entities(command.EntityQuery{UUID: &queryID, Dimension: dim.name}) {
		snap, ok := e.(*entitySnapshot)
		if !ok {
			continue
		}
		if ent, ok := snap.ref.(*mobEntity); ok {
			s.mobsMu.Lock()
			x, y, z := entity.PassengerPoint(ent.mob)
			s.mobsMu.Unlock()
			return seatVehicle{snap.id, snap.ref, x, y, z}, true
		}
		switch ref := snap.ref.(type) {
		case *boatEntity:
			s.boatsMu.Lock()
			x, y, z := entity.BoatSeat(ref.kind, 1, 0, false, ref.boat.X, ref.boat.Y, ref.boat.Z, ref.boat.Yaw)
			s.boatsMu.Unlock()
			return seatVehicle{snap.id, snap.ref, x, y, z}, true
		case *minecartEntity:
			s.minecartsMu.Lock()
			x, y, z := ref.cart.X, ref.cart.Y+entity.MinecartSeatY, ref.cart.Z
			s.minecartsMu.Unlock()
			return seatVehicle{snap.id, snap.ref, x, y, z}, true
		}
		return seatVehicle{snap.id, snap.ref, snap.pos.X, s.bodySeatY(snap), snap.pos.Z}, true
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

// seatGroup is one vehicle with the fixtures riding it in seat order.
type seatGroup struct {
	vehicle uuid.UUID
	id      int32
	w       *world.World
	ref     any
	riders  []*bodyMount
}

type seatRider struct {
	*bodyMount
	depth int
}

// Each pass owns its scratch through the last send, including command-triggered passes.
type seatScratch struct {
	riders    []seatRider
	carriers  []*fixtureEntity
	groups    []seatGroup
	parent    map[uuid.UUID]uuid.UUID
	byVehicle map[uuid.UUID]int
	ids       []int32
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
	seatScratchPool.Put(b)
}

// tickSeats places every nonliving rider and mob seated on a fixture, and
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
		v, ok := s.seatPoint(r.w, r.vehicle)
		if !ok || !r.place(v.x, v.y, v.z) {
			s.releaseBodyRider(r.bodyMount)
			continue
		}
		i, ok := scratch.byVehicle[r.vehicle]
		if !ok {
			i = scratch.addGroup(seatGroup{vehicle: r.vehicle, id: v.id, w: r.w, ref: v.ref})
		}
		g := &scratch.groups[i]
		g.riders = append(g.riders, r.bodyMount)
	}
	for _, f := range scratch.carriers {
		s.placeMobRiders(f)
		if _, ok := scratch.byVehicle[f.uuid]; !ok {
			scratch.addGroup(seatGroup{vehicle: f.uuid, id: f.id, w: f.w, ref: f})
		}
	}
	for i := range scratch.groups {
		scratch.ids = s.tellSeats(&scratch.groups[i], scratch.ids[:0])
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
	v, ok := s.seatPoint(f.w, f.uuid)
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
	for _, r := range g.riders {
		if r.body.riderSeat().mount.Load() == r {
			ids = append(ids, r.id)
		}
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
		r.vehicleID, r.seatList = g.id, published
		r.packet.Store(&packet)
	}
	if f, ok := g.ref.(*fixtureEntity); ok {
		f.seatedIDs = published
	} else if vehicle, ok := g.ref.(bodyRider); ok {
		vehicle.riderSeat().passengers.Store(&packet)
	}
	s.fixturesMu.Unlock()
	if ent, ok := g.ref.(*mobEntity); ok {
		s.tellMobFixtureSeats(ent, published[base:])
	}
	s.broadcastWorld(g.w, packet.id, packet.data)
	return ids
}

// tellMobFixtureSeats updates the pairing list and plays any occupancy transition.
func (s *Server) tellMobFixtureSeats(ent *mobEntity, ids []int32) {
	s.mobsMu.Lock()
	ent.seatedFixtures = ids
	sound := ent.mob.SetFixtureOccupied(len(ids) > 0)
	send, ok := mobVoiceIDSend(ent.w, ent.mob, sound, 1, 1)
	s.mobsMu.Unlock()
	if ok {
		s.sendMobSends([]mobSend{send})
	}
}

// bodyRiderIDs are the nonliving riders of the body with the entity ID.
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
	v, ok := s.seatPoint(m.w, m.vehicle)
	if ok {
		s.tellBodyDeparture(seatGroup{vehicle: m.vehicle, id: v.id, w: m.w, ref: v.ref})
	}
}

// releaseRemovedFixtureRider updates a happy ghast's home before the next seat pass.
func (s *Server) releaseRemovedFixtureRider(ent *fixtureEntity) {
	m := ent.mount.Load()
	if m == nil {
		return
	}
	s.mobsMu.Lock()
	mount, _ := s.mobByUUIDLocked(m.vehicle, s.dimensionOfWorld(m.w))
	if mount == nil || mount.w != m.w || mount.mob.Type != entity.TypeHappyGhast {
		s.mobsMu.Unlock()
		return
	}
	id := mount.mob.ID
	s.mobsMu.Unlock()
	if s.unlinkBodyRider(m) {
		s.tellBodyDeparture(seatGroup{vehicle: m.vehicle, id: id, w: m.w, ref: mount})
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
		s.tellMobFixtureSeats(ent, nil)
	}
	base := s.appendSeatedBaseIDs(nil, g.vehicle, g.ref)
	packet := outbound{id: protocol.IDPlaySetPassengers, data: setPassengersPayload(g.id, base)}
	if vehicle, ok := g.ref.(bodyRider); ok {
		vehicle.riderSeat().passengers.Store(nil)
	}
	s.broadcastWorld(g.w, packet.id, packet.data)
}

// seatParent reports which body a nonliving rider or a mob on a fixture rides.
func (s *Server) seatParent(identity uuid.UUID) uuid.UUID {
	s.fixturesMu.Lock()
	for _, m := range s.bodyMounts {
		if m.rider == identity {
			s.fixturesMu.Unlock()
			return m.vehicle
		}
	}
	s.fixturesMu.Unlock()
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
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

// seatedPassengers are the nonliving riders and the mobs sitting on a fixture.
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

// putBodyRiders adds nonliving passengers and mobs hosted by the body to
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

// startBodyRiding seats a nonliving body without allowing ride cycles.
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
