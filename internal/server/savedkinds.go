package server

import (
	"log/slog"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// savedKind is one non-mob kind as a chunk's entity file keeps it.
type savedKind interface {
	setSlot(slot int)
	slot() int
	idOf(body any) int32
	sweep(s *Server, out []departure) []departure
	collectTags(s *Server, tags map[*world.World]map[world.ChunkPos][]nbt.Tag)
	hasLive(s *Server, want uuid.UUID) bool
	scanUUIDs(s *Server, sc *uuidScan) bool
	readd(s *Server, body any)
	register(s *Server, bodies []any)
	answers(id string) bool
	load(h *mobHerd, s *Server, compound nbt.Compound, known map[uuid.UUID]bool, woken *wakeResult, fromDisk bool) bool
	summon(s *Server, w *world.World, name string, compound nbt.Compound) (int32, uuid.UUID, func(), bool)
}

// savedSpec is what a kind says beyond its trackedKind to be saved and woken.
type savedSpec[B any] struct {
	ids        func(id string) bool
	ofTag      func(*Server, *world.World, nbt.Compound) B
	summonOf   func(*Server, *world.World, nbt.Compound) B
	summonable bool
	show       func(*Server, B)
	afterLoad  func(*Server, B)
	carry      func(*mobHerd, *Server, nbt.Compound, map[uuid.UUID]bool, B, *wakeResult)
	tag        func(B) *nbt.OrderedCompound
	skip       func(B) bool
	gone       func(B) bool
	keep       func(B) bool
	keepDead   bool
	// hasDead is the kind's flag that a dead body is listed; without an unloaded
	// chunk the sweep runs only then.
	hasDead     func(*Server) *bool
	setList     func(*Server, []B)
	leave       func(*Server, B)
	restore     func(*Server, B)
	loadsOrigin bool
}

type savedBody[B comparable, S any] struct {
	savedSpec[B]
	k     *trackedKind[B, S]
	index int
	rides bool
}

func savedOf[B comparable, S any](k *trackedKind[B, S], spec savedSpec[B]) *savedBody[B, S] {
	var zero B
	_, rides := any(zero).(bodyRider)
	return &savedBody[B, S]{savedSpec: spec, k: k, rides: rides}
}

func (b *savedBody[B, S]) setSlot(slot int)    { b.index = slot }
func (b *savedBody[B, S]) slot() int           { return b.index }
func (b *savedBody[B, S]) idOf(body any) int32 { return b.k.id(body.(B)) }
func (b *savedBody[B, S]) answers(id string) bool {
	return b.ids != nil && b.ids(id)
}

// saveTag is a live body's tag, nil if it is not saved.
func (b *savedBody[B, S]) saveTag(body B) *nbt.OrderedCompound {
	if b.tag == nil || b.dead(body) || b.skip != nil && b.skip(body) {
		return nil
	}
	tag := b.tag(body)
	if tag != nil && b.rides {
		any(body).(bodyRider).riderSeat().saveMounted(tag)
	}
	return tag
}

func (b *savedBody[B, S]) dead(body B) bool {
	if b.gone != nil {
		return b.gone(body)
	}
	return b.k.dead(body)
}

func (b *savedBody[B, S]) chunkAt(body B) world.ChunkPos {
	p := b.k.pose(body)
	return world.ChunkPos{X: world.ChunkOf(p.x), Z: world.ChunkOf(p.z)}
}

func (b *savedBody[B, S]) sweep(s *Server, out []departure) []departure {
	k := b.k
	if b.tag == nil {
		return out
	}
	mu := k.lock(s)
	s.lockTick(mu)
	defer s.unlockTick(mu)
	var dead *bool
	switch {
	case b.hasDead != nil:
		dead = b.hasDead(s)
		if !*dead && !k.chunks(s).AnyUnloaded() {
			return out
		}
	case b.keepDead:
		if !anyInUnloaded(k.chunks(s), k.world) {
			return out
		}
	}
	list := k.list(s)
	alive := sweepSaved(*list, func(body B) bool {
		if b.dead(body) {
			return b.keepDead
		}
		if b.skip != nil && b.skip(body) {
			return true
		}
		pos := b.chunkAt(body)
		w := k.world(body)
		if w.ChunkLoaded(pos) || b.keep != nil && b.keep(body) {
			return true
		}
		tag := b.saveTag(body)
		if tag == nil {
			return true
		}
		out = append(out, departure{kind: b, body: body, w: w, pos: pos, tag: tag})
		if b.leave != nil {
			b.leave(s, body)
		}
		return false
	}, k.unfile)
	if b.setList != nil {
		b.setList(s, alive)
	} else {
		*list = alive
	}
	if dead != nil {
		*dead = false
	}
	return out
}

func (b *savedBody[B, S]) collectTags(s *Server, tags map[*world.World]map[world.ChunkPos][]nbt.Tag) {
	if b.tag == nil {
		return
	}
	mu := b.k.lock(s)
	mu.Lock()
	defer mu.Unlock()
	for _, body := range *b.k.list(s) {
		tag := b.saveTag(body)
		if tag == nil {
			continue
		}
		w, pos := b.k.world(body), b.chunkAt(body)
		if tags[w] == nil {
			tags[w] = make(map[world.ChunkPos][]nbt.Tag)
		}
		tags[w][pos] = append(tags[w][pos], tag)
	}
}

func (b *savedBody[B, S]) live(body B) bool {
	return !b.dead(body) && (b.skip == nil || !b.skip(body))
}

func (b *savedBody[B, S]) hasLive(s *Server, want uuid.UUID) bool {
	mu := b.k.lock(s)
	mu.Lock()
	defer mu.Unlock()
	body, ok := b.k.chunks(s).ByUUID(want)
	return ok && b.live(body)
}

func (b *savedBody[B, S]) scanUUIDs(s *Server, sc *uuidScan) bool {
	mu := b.k.lock(s)
	mu.Lock()
	defer mu.Unlock()
	for _, body := range *b.k.list(s) {
		if b.live(body) && sc.stop(b.k.uuid(body)) {
			return false
		}
	}
	return true
}

func (b *savedBody[B, S]) readd(s *Server, body any) {
	if b.restore == nil {
		restoreSaved(s, b.k, body.(B))
		return
	}
	mu := b.k.lock(s)
	mu.Lock()
	b.restore(s, body.(B))
	mu.Unlock()
}

func (b *savedBody[B, S]) register(s *Server, bodies []any) {
	for _, body := range bodies {
		if b.afterLoad != nil {
			b.afterLoad(s, body.(B))
		}
		b.show(s, body.(B))
	}
}

func (b *savedBody[B, S]) load(h *mobHerd, s *Server, compound nbt.Compound, known map[uuid.UUID]bool, woken *wakeResult, fromDisk bool) bool {
	var zero B
	body := b.ofTag(s, h.w, compound)
	if body == zero {
		return false
	}
	woken.bodies[b.index] = append(woken.bodies[b.index], body)
	if b.rides {
		woken.addBodySeat(any(body).(bodyRider), compound)
	}
	known[b.k.uuid(body)] = true
	if fromDisk && b.loadsOrigin {
		b.k.track(body).markOriginLoaded()
	}
	if b.carry != nil {
		b.carry(h, s, compound, known, body, woken)
	}
	return true
}

func (b *savedBody[B, S]) summon(s *Server, w *world.World, name string, compound nbt.Compound) (int32, uuid.UUID, func(), bool) {
	var zero B
	if !b.summonable || !b.answers(name) {
		return 0, uuid.Nil, nil, false
	}
	of := b.ofTag
	if b.summonOf != nil {
		of = b.summonOf
	}
	body := of(s, w, compound)
	if body == zero {
		return 0, uuid.Nil, nil, false
	}
	if b.afterLoad != nil {
		b.afterLoad(s, body)
	}
	return b.k.id(body), b.k.uuid(body), func() { b.show(s, body) }, true
}

func idIn(ids ...string) func(string) bool {
	return func(id string) bool {
		for _, want := range ids {
			if id == want {
				return true
			}
		}
		return false
	}
}

// savedKinds is the order of a chunk's entity file and of a UUID scan.
var savedKinds []savedKind

// wakeOrder is the kinds in the order a wake registers them, which decides
// the packets.
var wakeOrder []savedKind

var boatSaved, minecartSaved savedKind

func init() {
	items := savedOf(&itemTracker, savedSpec[*itemEntity]{
		ids: idIn(itemEntityID), ofTag: itemOfTag,
		show: (*Server).registerItem, hasDead: func(s *Server) *bool { return &s.itemHasDead },
		setList: (*Server).setItemsLocked, restore: (*Server).appendItemLocked, loadsOrigin: true,
		tag: func(it *itemEntity) *nbt.OrderedCompound {
			if _, ok := registry.ItemName(it.item.Stack.ItemID); !ok {
				slog.Error("could not name an item entity's stack for its save", "item", it.item.Stack.ItemID)
				return nil
			}
			return itemTag(it)
		},
	})
	arrows := savedOf(&arrowTracker, savedSpec[*arrowEntity]{
		ids: idIn(arrowEntityID, spectralArrowEntityID, tridentEntityID), ofTag: arrowOfTag, tag: arrowTag,
		show: (*Server).registerArrow, hasDead: func(s *Server) *bool { return &s.arrowHasDead },
		afterLoad: func(s *Server, it *arrowEntity) { it.arrow.OwnerID = s.resolveOwner(it.ownerUUID) },
	})
	thrown := savedOf(&thrownTracker, savedSpec[*thrownEntity]{
		ids: func(id string) bool {
			typ, _ := registry.EntityTypeID(id)
			_, ok := savedThrownKind(typ)
			return ok
		},
		ofTag: func(s *Server, w *world.World, c nbt.Compound) *thrownEntity {
			id, _ := nbt.Get[nbt.String](c, "id")
			typ, _ := registry.EntityTypeID(string(id))
			kind, _ := savedThrownKind(typ)
			return s.thrownOfTag(w, kind, string(id), c)
		},
		tag: thrownTag, show: (*Server).registerThrown, keepDead: true,
		skip:      func(it *thrownEntity) bool { return !thrownIsSaved(it) },
		afterLoad: func(s *Server, it *thrownEntity) { it.throwable.OwnerID = s.resolveOwner(it.ownerUUID) },
	})
	clouds := savedOf(&cloudTracker, savedSpec[*cloudEntity]{
		ids: idIn(cloudEntityID), ofTag: (*Server).cloudOfTag, tag: cloudTag, show: (*Server).registerCloud, keepDead: true,
		summonable: true,
		summonOf:   func(s *Server, w *world.World, c nbt.Compound) *cloudEntity { return s.buildCloudOfTag(w, c, false) },
	})
	fireworks := savedOf(&fireworkTracker, savedSpec[*fireworkEntity]{
		ids: idIn(fireworkEntityID), ofTag: (*Server).fireworkOfTag, tag: fireworkTag, show: (*Server).registerFirework, keepDead: true,
		summonable: true,
		afterLoad: func(s *Server, it *fireworkEntity) {
			it.ownerID = s.resolveOwner(it.ownerUUID)
			it.rocket.OwnerID = it.ownerID
		},
	})
	eyes := savedOf(&eyeTracker, savedSpec[*eyeEntity]{
		ids: idIn(eyeEntityID), ofTag: (*Server).eyeOfTag, tag: eyeTag, show: (*Server).registerEye, keepDead: true, summonable: true,
	})
	fangs := savedOf(&fangsTracker, savedSpec[*fangsEntity]{
		ids: idIn(fangsEntityID), ofTag: (*Server).fangsOfTag, tag: fangsTag, show: (*Server).registerFangs, keepDead: true, summonable: true,
	})
	bolts := savedOf(&boltTracker, savedSpec[*boltEntity]{})
	orbs := savedOf(&orbTracker, savedSpec[*orbEntity]{
		ids: idIn(orbEntityID), ofTag: orbOfTag, tag: orbTag, show: (*Server).registerOrb,
		hasDead: func(s *Server) *bool { return &s.orbHasDead },
	})
	tnts := savedOf(&tntTracker, savedSpec[*tntEntity]{
		ids: idIn(tntEntityID), ofTag: tntOfTag, tag: tntTag, show: (*Server).registerTNT, loadsOrigin: true,
		hasDead:   func(s *Server) *bool { return &s.tntHasDead },
		afterLoad: func(s *Server, it *tntEntity) { it.tnt.OwnerID = s.resolveOwner(it.ownerUUID) },
	})
	fallings := savedOf(&fallingTracker, savedSpec[*fallingEntity]{
		ids: idIn(fallingEntityID), ofTag: fallingOfTag, tag: fallingTag, show: (*Server).registerFalling, loadsOrigin: true,
		hasDead: func(s *Server) *bool { return &s.fallingHasDead },
	})
	paintings := savedOf(&paintingTracker, savedSpec[*paintingEntity]{
		ids: idIn(paintingEntityID), ofTag: paintingOfTag, tag: paintingTag, show: (*Server).registerPainting,
	})
	frames := savedOf(&frameTracker, savedSpec[*frameEntity]{
		ids: idIn(frameEntityID, glowFrameEntityID), ofTag: frameOfTag, tag: frameTag, show: (*Server).registerFrame,
		restore: (*Server).registerFrameLocked, leave: (*Server).removeFrameCellsLocked,
	})
	boats := savedOf(&boatTracker, savedSpec[*boatEntity]{
		ids:   func(id string) bool { return id != "" && entity.BoatKind(id) != "" },
		ofTag: boatOfTag, tag: boatTag, show: (*Server).registerBoat, keepDead: true, loadsOrigin: true,
		carry: func(h *mobHerd, s *Server, c nbt.Compound, known map[uuid.UUID]bool, it *boatEntity, woken *wakeResult) {
			it.carriedPassengers = h.standVehicleRiders(s, c, known, vehicleSeat{boat: it}, woken)
		},
	})
	minecarts := savedOf(&minecartTracker, savedSpec[*minecartEntity]{
		ids: idIn(entity.MinecartPlain, entity.MinecartChest, entity.MinecartHopper, entity.MinecartTNT,
			entity.MinecartFurnace, entity.MinecartCommand, entity.MinecartSpawner),
		ofTag: minecartOfTag, tag: minecartTag, show: (*Server).registerMinecart, keepDead: true, loadsOrigin: true,
		keep: func(it *minecartEntity) bool { return len(it.passengers) > 0 || it.boarding },
		carry: func(h *mobHerd, s *Server, c nbt.Compound, known map[uuid.UUID]bool, it *minecartEntity, woken *wakeResult) {
			it.carriedPassengers = h.standVehicleRiders(s, c, known, vehicleSeat{cart: it}, woken)
		},
	})
	stands := savedOf(&standTracker, savedSpec[*armorStandEntity]{
		ids: idIn(armorStandEntityID), ofTag: armorStandOfTag, tag: armorStandTag, show: (*Server).registerArmorStand, loadsOrigin: true,
	})
	crystals := savedOf(&endCrystalTracker, savedSpec[*endCrystalEntity]{
		ids: idIn(endCrystalEntityID), ofTag: endCrystalOfTag, tag: endCrystalTag, show: (*Server).registerEndCrystal, summonable: true,
	})
	mannequins := savedOf(&mannequinTracker, savedSpec[*mannequinEntity]{
		ids: idIn(mannequinEntityID), ofTag: mannequinOfTag, tag: mannequinTag, show: (*Server).registerMannequin, summonable: true,
	})
	fixtures := savedOf(&fixtureTracker, savedSpec[*fixtureEntity]{
		ids: idIn(entity.FixtureBlockDisplay, entity.FixtureItemDisplay, entity.FixtureTextDisplay,
			entity.FixtureInteraction, entity.FixtureMarker, entity.FixtureOminousItemSpawner, entity.FixtureCushion),
		ofTag: fixtureOfTag, gone: func(it *fixtureEntity) bool { return it.dead }, tag: fixtureTag, show: (*Server).registerFixture,
	})
	boatSaved, minecartSaved = boats, minecarts
	savedKinds = []savedKind{items, arrows, thrown, clouds, fireworks, eyes, fangs, bolts, orbs, tnts, fallings,
		paintings, frames, boats, minecarts, stands, crystals, mannequins, fixtures}
	wakeOrder = []savedKind{items, arrows, orbs, tnts, fallings, paintings, frames, boats, minecarts,
		stands, crystals, mannequins, fixtures, thrown, clouds, fireworks, eyes, fangs}
	if len(savedKinds) != savedKindCount {
		panic("savedKindCount is out of step with savedKinds")
	}
	for i, k := range savedKinds {
		k.setSlot(i)
	}
}
