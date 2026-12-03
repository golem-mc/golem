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
	"github.com/google/uuid"
)

// Seats of the display, interaction and marker fixtures: one of them rides
// any body by its UUID, and a mob can sit on a fixture. The seat pass
// places each rider at its vehicle's passenger point every tick and tells
// clients the vehicle's passenger list whenever it differs from the last.

const (
	passengersKey = "Passengers"
	// savedVehicleKey marks a rider hoisted out of its vehicle's Passengers on
	// a chunk load, and a fixture rider's saved compound until it is nested
	// back under its vehicle; it never reaches a command or a file.
	savedVehicleKey = "golem_vehicle"
	// seatDepthLimit bounds a walk up a ride chain.
	seatDepthLimit = 32
)

// ridingFixtureKind reports whether a saved compound is a fixture that rides.
func ridingFixtureKind(c nbt.Compound) bool {
	id, _ := nbt.Get[nbt.String](c, "id")
	switch string(id) {
	case entity.FixtureBlockDisplay, entity.FixtureItemDisplay, entity.FixtureTextDisplay,
		entity.FixtureInteraction, entity.FixtureMarker:
		return true
	}
	return false
}

// splitFixtureRiders is compound without the fixture compounds of its
// Passengers (a copy when it has any), and those riders. A marker seats no
// one, so its Passengers are dropped.
// vanilla: Marker.canAddPassenger
// vanilla: EntityType.loadPassengersRecursive
func splitFixtureRiders(compound nbt.Compound) (nbt.Compound, []nbt.Compound) {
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
		if c, ok := item.(nbt.CompoundTag); ok && ridingFixtureKind(c.Entries()) {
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

// hoistFixtureRiders lifts the fixture riders out of the tags' Passengers
// lists to the top level, each marked with the vehicle it rides, so a wake
// stands them up as bodies of their own.
func hoistFixtureRiders(tags []nbt.Tag) []nbt.Tag {
	var out []nbt.Tag
	for i, tag := range tags {
		c, ok := tag.(nbt.CompoundTag)
		if !ok {
			if out != nil {
				out = append(out, tag)
			}
			continue
		}
		rest, riders := splitFixtureRiders(c.Entries())
		identity, has := entityUUIDOfTag(rest)
		if len(riders) == 0 || !has {
			if out != nil {
				out = append(out, tag)
			}
			continue
		}
		if out == nil {
			out = slices.Clone(tags[:i])
		}
		out = append(out, rest)
		marked := make([]nbt.Tag, len(riders))
		for j, r := range riders {
			r = maps.Clone(r)
			r[savedVehicleKey] = nbt.UUIDToIntArray(identity)
			marked[j] = r
		}
		out = append(out, hoistFixtureRiders(marked)...)
	}
	if out == nil {
		return tags
	}
	return out
}

// nestFixtureRiders puts each marked fixture rider back under its vehicle's
// Passengers, as vanilla saves it, and drops the marker; one whose vehicle is
// not in the list stays top-level.
// vanilla: Entity.saveWithoutId
func nestFixtureRiders(entities []nbt.Tag) []nbt.Tag {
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
	for _, t := range entities {
		if c, ok := t.(nbt.CompoundTag); ok {
			if id, ok := entityUUIDOfTag(c); ok {
				present[id] = true
			}
		}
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
		id, ok := entityUUIDOfTag(c)
		if !ok || len(riders[id]) == 0 {
			return c
		}
		list, _ := nbt.Get[nbt.List](c.Entries(), passengersKey)
		items := slices.Clone(list.Items)
		for _, r := range riders[id] {
			items = append(items, withRiders(r))
		}
		delete(riders, id)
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

// fixtureSaveTag is fixtureTag with the marker of the vehicle it rides.
func fixtureSaveTag(ent *fixtureEntity) *nbt.OrderedCompound {
	tag := fixtureTag(ent)
	if ent.vehicle != uuid.Nil {
		tag.Set(savedVehicleKey, nbt.UUIDToIntArray(ent.vehicle))
	}
	return tag
}

// standFixtureRiders registers the fixtures of a Passengers list as riders of
// vehicle, recursively. They are placed at the vehicle's position and by the
// next seat pass at its passenger point.
// vanilla: SummonCommand.createEntity, EntityType.loadPassengersRecursive
func (s *Server) standFixtureRiders(w *world.World, vehicle uuid.UUID, x, y, z float64, riders []nbt.Compound) {
	for _, r := range riders {
		rest, nested := splitFixtureRiders(r)
		id, _ := nbt.Get[nbt.String](rest, "id")
		ent := fixtureOfTag(s, w, summonTag(rest, string(id), x, y, z))
		if ent == nil || s.summonDuplicate(ent.uuid) {
			continue
		}
		ent.vehicle = vehicle
		s.registerFixture(ent)
		s.standFixtureRiders(w, ent.uuid, x, y, z, nested)
	}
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
	riders  []*fixtureEntity
}

type seatRider struct {
	ent     *fixtureEntity
	vehicle uuid.UUID
	depth   int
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

// tickSeats places every fixture rider and mob seated on a fixture, and
// tells clients each vehicle's passenger list that changed. A rider whose
// vehicle is gone is let go where it stands.
// vanilla: Entity.rideTick, Entity.positionRider, Entity.remove (ejectPassengers)
func (s *Server) tickSeats() {
	var scratch *seatScratch
	s.fixturesMu.Lock()
	for _, ent := range s.fixtures {
		if ent.dead || (ent.vehicle == uuid.Nil && len(ent.mobRiders) == 0) {
			continue
		}
		if scratch == nil {
			scratch = seatScratchPool.Get().(*seatScratch)
		}
		if ent.vehicle != uuid.Nil {
			scratch.riders = append(scratch.riders, seatRider{ent: ent, vehicle: ent.vehicle})
		}
		if len(ent.mobRiders) > 0 {
			scratch.carriers = append(scratch.carriers, ent)
		}
	}
	if scratch == nil && len(s.seatHosts) > 0 {
		scratch = seatScratchPool.Get().(*seatScratch)
	}
	for _, host := range s.seatHosts {
		scratch.carriers = append(scratch.carriers, host)
	}
	s.fixturesMu.Unlock()
	if scratch == nil {
		s.ridingFixtures.Store(0)
		return
	}
	defer scratch.release()
	riders := scratch.riders
	s.ridingFixtures.Store(int32(len(riders)))

	// A rider whose vehicle rides too waits for it to be placed.
	for _, r := range riders {
		scratch.parent[r.ent.uuid] = r.vehicle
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
		v, ok := s.seatPoint(r.ent.w, r.vehicle)
		if !ok {
			s.releaseFixtureRider(r.ent)
			continue
		}
		s.fixturesMu.Lock()
		r.ent.vehicleID = v.id
		moved := r.ent.x != v.x || r.ent.y != v.y || r.ent.z != v.z
		yaw, pitch := r.ent.yaw, r.ent.pitch
		s.fixturesMu.Unlock()
		if moved {
			s.teleportFixture(r.ent, player.Position{X: v.x, Y: v.y, Z: v.z, Yaw: yaw, Pitch: pitch})
		}
		i, ok := scratch.byVehicle[r.vehicle]
		if !ok {
			i = scratch.addGroup(seatGroup{vehicle: r.vehicle, id: v.id, w: r.ent.w, ref: v.ref})
		}
		g := &scratch.groups[i]
		g.riders = append(g.riders, r.ent)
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
	for _, r := range g.riders {
		ids = append(ids, r.id)
	}
	s.fixturesMu.Lock()
	var told []int32
	if len(g.riders) > 0 {
		told = g.riders[0].seatList
	} else if f, ok := g.ref.(*fixtureEntity); ok {
		told = f.seatedIDs
	}
	same := slices.Equal(told, ids)
	var published []int32
	if !same {
		// The published list outlives this pass's scratch and is read by pairing.
		published = slices.Clone(ids)
		for _, r := range g.riders {
			r.seatList = published
		}
		if f, ok := g.ref.(*fixtureEntity); ok {
			f.seatedIDs = published
		}
	}
	s.fixturesMu.Unlock()
	if same {
		return ids
	}
	if ent, ok := g.ref.(*mobEntity); ok {
		s.tellMobFixtureSeats(ent, published[base:])
	}
	s.broadcastWorld(g.w, protocol.IDPlaySetPassengers, setPassengersPayload(g.id, published))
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

// fixtureRiderIDs are the fixtures riding the body with the entity ID.
func (s *Server) fixtureRiderIDs(vehicleID int32) []int32 {
	if s.ridingFixtures.Load() == 0 {
		return nil
	}
	s.fixturesMu.Lock()
	defer s.fixturesMu.Unlock()
	var ids []int32
	for _, ent := range s.fixtures {
		if ent.vehicle != uuid.Nil && ent.vehicleID == vehicleID && !ent.dead {
			ids = append(ids, ent.id)
		}
	}
	return ids
}

// releaseFixtureRider lets a fixture go of its vehicle where it stands and
// tells clients the vehicle's passengers without it.
// vanilla: Entity.stopRiding
func (s *Server) releaseFixtureRider(ent *fixtureEntity) {
	vehicle, w := s.unlinkFixtureRider(ent), ent.w
	if vehicle == uuid.Nil {
		return
	}
	v, ok := s.seatPoint(w, vehicle)
	if !ok {
		return
	}
	s.tellFixtureDeparture(&seatGroup{vehicle: vehicle, id: v.id, w: w, ref: v.ref})
}

func (s *Server) unlinkFixtureRider(ent *fixtureEntity) uuid.UUID {
	s.fixturesMu.Lock()
	vehicle := ent.vehicle
	ent.vehicle, ent.vehicleID, ent.seatList = uuid.Nil, 0, nil
	s.fixturesMu.Unlock()
	return vehicle
}

// releaseRemovedFixtureRider refreshes a happy ghast's seats when a fixture leaves the world.
func (s *Server) releaseRemovedFixtureRider(ent *fixtureEntity) {
	vehicle, w := s.unlinkFixtureRider(ent), ent.w
	if vehicle == uuid.Nil {
		return
	}
	s.mobsMu.Lock()
	mount, _ := s.mobByUUIDLocked(vehicle, s.dimensionOfWorld(w))
	if mount == nil || mount.w != w || mount.mob.Type != entity.TypeHappyGhast {
		s.mobsMu.Unlock()
		return
	}
	id := mount.mob.ID
	s.mobsMu.Unlock()
	s.tellFixtureDeparture(&seatGroup{vehicle: vehicle, id: id, w: w, ref: mount})
}

func (s *Server) tellFixtureDeparture(g *seatGroup) {
	s.fixturesMu.Lock()
	for _, other := range s.fixtures {
		if other.vehicle == g.vehicle && other.w == g.w && !other.dead {
			g.riders = append(g.riders, other)
		}
	}
	s.fixturesMu.Unlock()
	if len(g.riders) == 0 {
		// The told list is what is left of the base passengers.
		s.fixturesMu.Lock()
		if f, ok := g.ref.(*fixtureEntity); ok {
			f.seatedIDs = nil
		}
		s.fixturesMu.Unlock()
		if m, ok := g.ref.(*mobEntity); ok {
			s.tellMobFixtureSeats(m, nil)
		}
		s.broadcastWorld(g.w, protocol.IDPlaySetPassengers, setPassengersPayload(g.id, s.appendSeatedBaseIDs(nil, g.vehicle, g.ref)))
		return
	}
	s.tellSeats(g, nil)
}

// seatParent is the UUID of the body a fixture or a mob on a fixture rides,
// uuid.Nil for neither.
func (s *Server) seatParent(identity uuid.UUID) uuid.UUID {
	s.fixturesMu.Lock()
	for _, ent := range s.fixtures {
		if ent.uuid == identity && !ent.dead {
			vehicle := ent.vehicle
			s.fixturesMu.Unlock()
			return vehicle
		}
	}
	s.fixturesMu.Unlock()
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	if m, _ := s.mobByUUIDLocked(identity, nil); m != nil && m.fixtureSeat != nil {
		return m.fixtureSeat.uuid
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
	case *fixtureEntity:
		s.fixturesMu.Lock()
		w, identity = ref.w, ref.vehicle
		s.fixturesMu.Unlock()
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
	for _, e := range (worldScope{srv: s}).Entities(command.EntityQuery{UUID: &identity, Dimension: s.dimensionOfWorld(w).name}) {
		return e, true
	}
	return nil, false
}

// seatedPassengers are the fixtures riding the body, and the mobs sitting on
// it when it is a fixture.
func (s *Server) seatedPassengers(e *entitySnapshot) []command.Entity {
	if s.ridingFixtures.Load() == 0 && !isFixtureRef(e.ref) {
		s.fixturesMu.Lock()
		hosted := s.seatHosts[e.uuid] != nil
		s.fixturesMu.Unlock()
		if !hosted {
			return nil
		}
	}
	var out []command.Entity
	s.fixturesMu.Lock()
	for _, ent := range s.fixtures {
		if ent.vehicle == e.uuid && !ent.dead {
			if snap := s.fixtureSnapshot(ent, nil); snap != nil {
				out = append(out, snap)
			}
		}
	}
	var mobs []*mobEntity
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

func isFixtureRef(ref any) bool {
	_, ok := ref.(*fixtureEntity)
	return ok
}

// putFixtureRiders nests the fixtures riding the body, and the mobs seated
// on it when it is a fixture, an armor stand or a mannequin, under Passengers.
// vanilla: Entity.saveWithoutId
func (s *Server) putFixtureRiders(tag nbt.CompoundTag, identity uuid.UUID) {
	var nested []nbt.Tag
	var riders []uuid.UUID
	s.fixturesMu.Lock()
	var mobs []*mobEntity
	if host := s.seatHosts[identity]; host != nil {
		mobs = slices.Clone(host.mobRiders)
	}
	if s.ridingFixtures.Load() == 0 && len(mobs) == 0 {
		s.fixturesMu.Unlock()
		return
	}
	for _, ent := range s.fixtures {
		if ent.vehicle == identity && !ent.dead {
			nested = append(nested, fixtureTagWithMode(ent, ent.kind, commandEntityTag))
			riders = append(riders, ent.uuid)
		}
	}
	s.fixturesMu.Unlock()
	for i, t := range nested {
		s.putFixtureRiders(t.(nbt.CompoundTag), riders[i])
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

// startFixtureRiding seats a fixture on the vehicle. The chain above the
// vehicle must not hold the fixture. vanilla: Entity.startRiding
func (s *Server) startFixtureRiding(ent *fixtureEntity, vehicle *entitySnapshot) bool {
	s.fixturesMu.Lock()
	if ent.dead || ent.vehicle != uuid.Nil || ent.uuid == vehicle.uuid || ent.kind == entity.FixtureCushion {
		s.fixturesMu.Unlock()
		return false
	}
	if f, ok := vehicle.ref.(*fixtureEntity); ok && f.kind == entity.FixtureMarker {
		s.fixturesMu.Unlock()
		return false
	}
	s.fixturesMu.Unlock()
	if s.seatChainHas(vehicle.uuid, ent.uuid) {
		return false
	}
	s.fixturesMu.Lock()
	ent.vehicle, ent.vehicleID = vehicle.uuid, vehicle.id
	s.fixturesMu.Unlock()
	s.tickSeats()
	return true
}

// stopFixtureRiding lets a fixture go of its vehicle.
func (s *Server) stopFixtureRiding(ent *fixtureEntity) { s.releaseFixtureRider(ent) }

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
		s.fixturesMu.Lock()
		for _, other := range s.fixtures {
			if other.vehicle == f.uuid && !other.dead {
				g.riders = append(g.riders, other)
			}
		}
		s.fixturesMu.Unlock()
		s.tellSeats(g, nil)
	}
}
