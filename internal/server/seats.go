package server

import (
	"maps"
	"slices"
	"sync"
	"sync/atomic"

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

// seatRiderKind reports whether a saved passenger uses the shared seat pass.
func seatRiderKind(c nbt.Compound) bool {
	id, _ := nbt.Get[nbt.String](c, "id")
	switch registry.Qualify(string(id)) {
	case entity.FixtureBlockDisplay, entity.FixtureItemDisplay, entity.FixtureTextDisplay,
		entity.FixtureInteraction, entity.FixtureMarker, armorStandEntityID, mannequinEntityID:
		return true
	}
	return false
}

// splitSeatRiders is compound without the shared riders of its
// Passengers (a copy when it has any), and those riders. A marker seats no
// one, so its Passengers are dropped.
// vanilla: Marker.canAddPassenger
// vanilla: EntityType.loadPassengersRecursive
func splitSeatRiders(compound nbt.Compound) (nbt.Compound, []nbt.Compound) {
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
		if c, ok := item.(nbt.CompoundTag); ok && seatRiderKind(c.Entries()) {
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

// hoistSeatRiders lifts the shared riders to the top level, each marked
// with its vehicle, so they wake as bodies of their own.
func hoistSeatRiders(tags []nbt.Tag) []nbt.Tag {
	var out []nbt.Tag
	for i, tag := range tags {
		var descendants []nbt.Tag
		var changed bool
		if c, ok := tag.(nbt.CompoundTag); ok {
			tag, changed = hoistSeatChildren(c, &descendants)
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

func hoistSeatChildren(c nbt.CompoundTag, out *[]nbt.Tag) (nbt.CompoundTag, bool) {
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
			if seatRiderKind(r.Entries()) {
				r = nbt.Snapshot(r).(nbt.CompoundTag)
				r.Set(savedVehicleKey, nbt.UUIDToIntArray(id))
				slot := len(*out)
				*out = append(*out, r)
				child, _ := hoistSeatChildren(r, out)
				(*out)[slot] = child
				if !changed {
					items = slices.Clone(list.Items[:i])
					changed = true
				}
				continue
			}
			var updated bool
			item, updated = hoistSeatChildren(r, out)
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

// nestSeatRiders puts each marked rider back under its vehicle's
// Passengers, as vanilla saves it, and drops the marker; one whose vehicle is
// not in the list stays top-level.
// vanilla: Entity.saveWithoutId
func nestSeatRiders(entities []nbt.Tag) []nbt.Tag {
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

// standSeatRiders summons the bodies the shared seat pass places, recursively.
func (s *Server) standSeatRiders(w *world.World, vehicle uuid.UUID, x, y, z float64, riders []nbt.Compound) {
	for _, r := range riders {
		kind, _ := nbt.Get[nbt.String](r, "id")
		id := registry.Qualify(string(kind))
		rest, nested := splitSeatRiders(r)
		tag := summonTag(rest, id, x, y, z)
		ref := s.seatRiderOfTag(w, id, tag)
		if ref == nil || s.summonDuplicate(ref.uuid) {
			continue
		}
		switch ent := ref.ref.(type) {
		case *fixtureEntity:
			s.registerFixture(ent)
		case *armorStandEntity:
			s.registerArmorStand(ent)
		case *mannequinEntity:
			s.registerMannequin(ent)
		}
		s.attachSeat(ref, vehicle)
		s.standSeatRiders(w, ref.uuid, x, y, z, nested)
	}
}

// riderSeat is the active link as read by tracking, simulation and saving,
// each of which can hold a different entity lock.
type riderSeat struct {
	link atomic.Pointer[seatLink]
}

type seatLink struct {
	ref     any
	w       *world.World
	uuid    uuid.UUID
	id      int32
	vehicle uuid.UUID
	told    atomic.Pointer[seatPacket]
}

type seatPacket struct {
	vehicleID int32
	ref       any
	ids       []int32
}

func seatOf(ref any) *riderSeat {
	switch ent := ref.(type) {
	case *fixtureEntity:
		return &ent.riderSeat
	case *armorStandEntity:
		return &ent.riderSeat
	case *mannequinEntity:
		return &ent.riderSeat
	}
	return nil
}

func (s *Server) seatRiderOfTag(w *world.World, id string, tag nbt.Compound) *seatLink {
	switch id {
	case armorStandEntityID:
		if ent := armorStandOfTag(s, w, tag); ent != nil {
			return &seatLink{ref: ent, w: w, uuid: ent.uuid, id: ent.stand.ID}
		}
	case mannequinEntityID:
		if ent := mannequinOfTag(s, w, tag); ent != nil {
			return &seatLink{ref: ent, w: w, uuid: ent.uuid, id: ent.mannequin.ID}
		}
	default:
		if ent := fixtureOfTag(s, w, tag); ent != nil {
			return &seatLink{ref: ent, w: w, uuid: ent.uuid, id: ent.id}
		}
	}
	return nil
}

func (r *riderSeat) seatPairing(packets []outbound) []outbound {
	if link := r.link.Load(); link != nil {
		if told := link.told.Load(); told != nil {
			// A viewer that met the vehicle first learns the link after the rider's spawn.
			packets = append(packets, outbound{id: protocol.IDPlaySetPassengers,
				data: setPassengersPayload(told.vehicleID, told.ids)})
		}
	}
	return packets
}

func (r *riderSeat) saveSeat(tag nbt.CompoundTag) nbt.CompoundTag {
	if link := r.link.Load(); link != nil {
		tag.Set(savedVehicleKey, nbt.UUIDToIntArray(link.vehicle))
	}
	return tag
}

func (w *wakeResult) savedSeat(link *seatLink, tag nbt.Compound) {
	if vehicle, ok := nbt.UUIDField(tag, savedVehicleKey); ok && vehicle != uuid.Nil {
		link.vehicle = vehicle
		w.seatRiders = append(w.seatRiders, link)
	}
}

func (s *Server) attachSeat(link *seatLink, vehicle uuid.UUID) bool {
	link.vehicle = vehicle
	s.mobsMu.Lock()
	s.fixturesMu.Lock()
	if !seatOf(link.ref).link.CompareAndSwap(nil, link) {
		s.fixturesMu.Unlock()
		s.mobsMu.Unlock()
		return false
	}
	s.seatRiders = append(s.seatRiders, link)
	var send mobSend
	var playSound bool
	if mount := s.happyGhastSeatVehicleLocked(link); mount != nil {
		// A loaded rider counts before the first seat pass.
		sound := mount.SetSharedSeatOccupied(true)
		send, playSound = mobVoiceIDSend(link.w, mount, sound, 1, 1)
	}
	s.fixturesMu.Unlock()
	s.mobsMu.Unlock()
	if playSound {
		s.sendMobSends([]mobSend{send})
	}
	if ent, ok := link.ref.(*mannequinEntity); ok {
		s.mannequinsMu.Lock()
		ent.mannequin.Pose = protocol.PoseStanding
		s.mannequinsMu.Unlock()
	}
	return true
}

// seatVehicle is a vehicle and its point for the rider being placed.
type seatVehicle struct {
	id      int32
	ref     any
	x, y, z float64
}

// seatPoint finds the body with the identity in w's dimension and the point
// its passengers are attached at: a mob's own attachment, otherwise the top
// of its box; a boat and a cart have their seat. vanilla: Entity.getPassengerRidingPosition
func (s *Server) seatPoint(w *world.World, identity uuid.UUID, index, count int) (seatVehicle, bool) {
	dim := s.dimensionOfWorld(w)
	// Keep riders seated until the mob tick sends the corpse's removal.
	// vanilla: LivingEntity.tickDeath, Entity.setRemoved
	s.mobsMu.Lock()
	if ent, _ := s.mobOrCorpseByUUIDLocked(identity, dim); ent != nil && ent.w == w {
		x, y, z := entity.PassengerPoint(ent.mob, index)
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
			x, y, z := entity.PassengerPoint(ent.mob, index)
			s.mobsMu.Unlock()
			return seatVehicle{snap.id, snap.ref, x, y, z}, true
		}
		switch ref := snap.ref.(type) {
		case *boatEntity:
			s.boatsMu.Lock()
			base := len(ref.passengers)
			x, y, z := entity.BoatSeat(ref.kind, base+count, base+index, false, ref.boat.X, ref.boat.Y, ref.boat.Z, ref.boat.Yaw)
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
	riders  []*seatLink
	placed  int
}

type seatRider struct {
	link  *seatLink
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

// tickSeats places shared riders in vehicle order, then publishes changed passenger lists.
// vanilla: Entity.rideTick, Entity.positionRider
func (s *Server) tickSeats() {
	var scratch *seatScratch
	s.fixturesMu.Lock()
	if len(s.seatRiders) > 0 || len(s.seatHosts) > 0 {
		scratch = seatScratchPool.Get().(*seatScratch)
		for _, link := range s.seatRiders {
			scratch.riders = append(scratch.riders, seatRider{link: link})
		}
		for _, host := range s.seatHosts {
			scratch.carriers = append(scratch.carriers, host)
		}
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
	s.fixturesMu.Unlock()
	if scratch == nil {
		return
	}
	defer scratch.release()
	riders := scratch.riders

	// A rider whose vehicle rides too waits for it to be placed.
	for _, r := range riders {
		scratch.parent[r.link.uuid] = r.link.vehicle
		i, grouped := scratch.byVehicle[r.link.vehicle]
		if !grouped {
			i = scratch.addGroup(seatGroup{vehicle: r.link.vehicle, w: r.link.w})
		}
		scratch.groups[i].riders = append(scratch.groups[i].riders, r.link)
	}
	for i := range riders {
		for at := riders[i].link.vehicle; riders[i].depth < seatDepthLimit; riders[i].depth++ {
			next, ok := scratch.parent[at]
			if !ok {
				break
			}
			at = next
		}
	}
	slices.SortStableFunc(riders, func(a, b seatRider) int { return a.depth - b.depth })

	for _, r := range riders {
		link := r.link
		g := &scratch.groups[scratch.byVehicle[link.vehicle]]
		v, found := s.seatPoint(link.w, link.vehicle, g.placed, len(g.riders))
		if !found {
			s.detachSeat(link)
			continue
		}
		s.placeSeatRider(link, v)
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

func (s *Server) placeSeatRider(link *seatLink, v seatVehicle) {
	switch ent := link.ref.(type) {
	case *fixtureEntity:
		s.fixturesMu.Lock()
		moved := ent.x != v.x || ent.y != v.y || ent.z != v.z
		yaw, pitch := ent.yaw, ent.pitch
		s.fixturesMu.Unlock()
		if moved {
			s.teleportFixture(ent, player.Position{X: v.x, Y: v.y, Z: v.z, Yaw: yaw, Pitch: pitch})
		}
	case *armorStandEntity:
		s.armorStandsMu.Lock()
		defer s.armorStandsMu.Unlock()
		if ent.link.Load() != link || ent.stand.Dead {
			return
		}
		a := ent.stand
		moved := a.X != v.x || a.Y != v.y || a.Z != v.z
		a.SetPos(v.x, v.y, v.z)
		a.ResetRidingMotion()
		if moved {
			standTracker.invalidatePistonGrid(s, ent)
		}
	case *mannequinEntity:
		s.mannequinsMu.Lock()
		defer s.mannequinsMu.Unlock()
		if ent.link.Load() != link || ent.mannequin.Dead {
			return
		}
		m := ent.mannequin
		y := v.y - m.VehicleAttachmentY()
		moved := m.X != v.x || m.Y != y || m.Z != v.z
		m.SetPos(v.x, y, v.z)
		m.ResetRidingMotion()
		if moved {
			mannequinTracker.invalidatePistonGrid(s, ent)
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
	g.riders = slices.DeleteFunc(g.riders, func(r *seatLink) bool { return seatOf(r.ref).link.Load() != r })
	for _, r := range g.riders {
		ids = append(ids, r.id)
	}
	var told []int32
	if len(g.riders) > 0 {
		if packet := g.riders[0].told.Load(); packet != nil && packet.vehicleID == g.id {
			told = packet.ids
		}
	} else if f, ok := g.ref.(*fixtureEntity); ok {
		told = f.seatedIDs
	}
	same := slices.Equal(told, ids)
	var published []int32
	if !same {
		published = slices.Clone(ids)
		if len(g.riders) > 0 {
			packet := &seatPacket{vehicleID: g.id, ref: g.ref, ids: published}
			for _, r := range g.riders {
				r.told.Store(packet)
			}
		}
		if f, ok := g.ref.(*fixtureEntity); ok {
			f.seatedIDs = published
		}
	}
	s.fixturesMu.Unlock()
	if !same {
		s.publishSeats(g, published, base)
	}
	return ids
}

func (s *Server) publishSeats(g *seatGroup, ids []int32, base int) {
	if ent, ok := g.ref.(*mobEntity); ok {
		s.mobsMu.Lock()
		ent.extraRiderIDs = ids[base:]
		s.mobsMu.Unlock()
	}
	s.broadcastWorld(g.w, protocol.IDPlaySetPassengers, setPassengersPayload(g.id, ids))
}

// extraRiderIDs are the shared riders seated on the given vehicle.
func (s *Server) extraRiderIDs(vehicleID int32) []int32 {
	s.fixturesMu.Lock()
	defer s.fixturesMu.Unlock()
	var ids []int32
	for _, r := range s.seatRiders {
		if told := r.told.Load(); told != nil && told.vehicleID == vehicleID {
			ids = append(ids, r.id)
		}
	}
	return ids
}

func (s *Server) ridersOfLocked(vehicle uuid.UUID) []*seatLink {
	var riders []*seatLink
	for _, r := range s.seatRiders {
		if r.vehicle == vehicle {
			riders = append(riders, r)
		}
	}
	return riders
}

func (s *Server) detachSeat(link *seatLink) bool {
	s.mobsMu.Lock()
	s.fixturesMu.Lock()
	if !seatOf(link.ref).link.CompareAndSwap(link, nil) {
		s.fixturesMu.Unlock()
		s.mobsMu.Unlock()
		return false
	}
	s.seatRiders = slices.DeleteFunc(s.seatRiders, func(r *seatLink) bool { return r == link })
	var send mobSend
	var playSound bool
	if mount := s.happyGhastSeatVehicleLocked(link); mount != nil {
		occupied := slices.ContainsFunc(s.seatRiders, func(r *seatLink) bool {
			return r.vehicle == link.vehicle && r.w == link.w
		})
		sound := mount.SetSharedSeatOccupied(occupied)
		send, playSound = mobVoiceIDSend(link.w, mount, sound, 1, 1)
	}
	s.fixturesMu.Unlock()
	s.mobsMu.Unlock()
	if playSound {
		s.sendMobSends([]mobSend{send})
	}
	return true
}

// The caller holds mobsMu.
func (s *Server) happyGhastSeatVehicleLocked(link *seatLink) *entity.Mob {
	mount, _ := s.mobByUUIDLocked(link.vehicle, s.dimensionOfWorld(link.w))
	if mount != nil && mount.w == link.w && mount.mob.Type == entity.TypeHappyGhast {
		return mount.mob
	}
	return nil
}

// releaseSeat removes a rider from the shared seat pass and updates the vehicle's list.
func (s *Server) releaseSeat(link *seatLink) {
	if !s.detachSeat(link) {
		return
	}
	told := link.told.Load()
	if told == nil {
		return
	}
	s.fixturesMu.Lock()
	riders := s.ridersOfLocked(link.vehicle)
	s.fixturesMu.Unlock()
	g := &seatGroup{vehicle: link.vehicle, id: told.vehicleID, w: link.w, ref: told.ref, riders: riders}
	if len(riders) == 0 {
		if f, ok := g.ref.(*fixtureEntity); ok {
			s.fixturesMu.Lock()
			f.seatedIDs = nil
			s.fixturesMu.Unlock()
		}
		base := s.appendSeatedBaseIDs(nil, g.vehicle, g.ref)
		s.publishSeats(g, base, len(base))
		return
	}
	s.tellSeats(g, nil)
}

// seatParent is the UUID of the vehicle the body rides, uuid.Nil for none.
func (s *Server) seatParent(identity uuid.UUID) uuid.UUID {
	s.fixturesMu.Lock()
	for _, r := range s.seatRiders {
		if r.uuid == identity {
			s.fixturesMu.Unlock()
			return r.vehicle
		}
	}
	s.fixturesMu.Unlock()
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	if m, _ := s.mobByUUIDLocked(identity, nil); m != nil {
		switch {
		case m.fixtureSeat != nil:
			return m.fixtureSeat.uuid
		case m.vehicle != nil:
			return m.vehicle.uuid
		case m.cart != nil:
			return m.cart.uuid
		case m.mob.Vehicle != nil:
			return m.mob.Vehicle.UUID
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
	if seat := seatOf(ref); seat != nil {
		if link := seat.link.Load(); link != nil {
			w, identity = link.w, link.vehicle
		}
	}
	switch ref := ref.(type) {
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

// seatedPassengers returns the shared riders and the mobs hosted by the body.
func (s *Server) seatedPassengers(e *entitySnapshot) []command.Entity {
	s.fixturesMu.Lock()
	riders := s.ridersOfLocked(e.uuid)
	var mobs []*mobEntity
	if f, ok := e.ref.(*fixtureEntity); ok {
		mobs = slices.Clone(f.mobRiders)
	} else if host := s.seatHosts[e.uuid]; host != nil {
		mobs = slices.Clone(host.mobRiders)
	}
	s.fixturesMu.Unlock()
	var out []command.Entity
	for _, r := range riders {
		if snap := s.seatRiderSnapshot(r.ref); snap != nil {
			out = append(out, snap)
		}
	}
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

func (s *Server) seatRiderSnapshot(ref any) *entitySnapshot {
	switch ent := ref.(type) {
	case *fixtureEntity:
		s.fixturesMu.Lock()
		defer s.fixturesMu.Unlock()
		return s.fixtureSnapshot(ent, nil)
	case *armorStandEntity:
		s.armorStandsMu.Lock()
		defer s.armorStandsMu.Unlock()
		return s.armorStandSnapshot(ent, nil)
	case *mannequinEntity:
		s.mannequinsMu.Lock()
		defer s.mannequinsMu.Unlock()
		return s.mannequinSnapshot(ent, nil)
	}
	return nil
}

// putSeatRiders nests the shared riders and hosted mobs under Passengers.
// vanilla: Entity.saveWithoutId
func (s *Server) putSeatRiders(tag nbt.CompoundTag, identity uuid.UUID) {
	s.fixturesMu.Lock()
	riders := s.ridersOfLocked(identity)
	var mobs []*mobEntity
	if host := s.seatHosts[identity]; host != nil {
		mobs = slices.Clone(host.mobRiders)
	}
	s.fixturesMu.Unlock()
	var nested []nbt.Tag
	for _, rider := range riders {
		t := s.seatRiderTag(rider.ref)
		if t == nil {
			continue
		}
		s.putSeatRiders(t, rider.uuid)
		nested = append(nested, t)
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

func (s *Server) seatRiderTag(ref any) nbt.CompoundTag {
	if ent, ok := ref.(*fixtureEntity); ok {
		s.fixturesMu.Lock()
		defer s.fixturesMu.Unlock()
		if ent.dead {
			return nil
		}
		return fixtureTagWithMode(ent, ent.kind, commandEntityTag)
	}
	snap := s.seatRiderSnapshot(ref)
	if snap == nil {
		return nil
	}
	tag, _, _ := snap.tagAndRiders()
	tag.Set("id", nbt.String(snap.typ))
	return tag
}

// startSeatRiding mounts a shared rider for /ride. vanilla: Entity.startRiding
func (s *Server) startSeatRiding(rider, vehicle *entitySnapshot) bool {
	if f, ok := rider.ref.(*fixtureEntity); ok && f.kind == entity.FixtureCushion {
		return false
	}
	if f, ok := vehicle.ref.(*fixtureEntity); ok && f.kind == entity.FixtureMarker {
		return false
	}
	if s.seatChainHas(vehicle.uuid, rider.uuid) {
		return false
	}
	w := s.findDimension(rider.dim).w
	if !s.attachSeat(&seatLink{ref: rider.ref, w: w, uuid: rider.uuid, id: rider.id}, vehicle.uuid) {
		return false
	}
	s.tickSeats()
	return true
}

func (s *Server) stopSeatRiding(ref any) {
	if seat := seatOf(ref); seat != nil {
		if link := seat.link.Load(); link != nil {
			s.releaseSeat(link)
		}
	}
}

// dismountSeat finds the living rider's standing spot using the vehicle's dismount rules.
// vanilla: LivingEntity.dismountVehicle
func (e *entitySnapshot) dismountSeat() {
	s := e.srv
	if _, ok := e.ref.(*fixtureEntity); ok {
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
		s.fixturesMu.Lock()
		riders := s.ridersOfLocked(f.uuid)
		s.fixturesMu.Unlock()
		g := &seatGroup{vehicle: f.uuid, id: f.id, w: w, ref: f, riders: riders}
		s.tellSeats(g, nil)
	}
}
