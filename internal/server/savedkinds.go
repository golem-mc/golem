package server

import (
	"log/slog"
	"sync"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type savedKind interface {
	setSlot(slot int)
	slot() int
	idOf(body any) int32
	saveLock(s *Server) *sync.Mutex
	sweep(s *Server, out []departure) []departure
	unseat(s *Server, body any)
	collectTags(s *Server, tags map[*world.World]map[world.ChunkPos][]nbt.Tag)
	hasLive(s *Server, want uuid.UUID) bool
	scanUUIDs(s *Server, into map[uuid.UUID]bool)
	readd(s *Server, body any)
	register(s *Server, bodies []any)
	loadable(id string) bool
	load(h *mobHerd, s *Server, compound nbt.Compound, known map[uuid.UUID]bool, woken *wakeResult, fromDisk bool) bool
	summon(s *Server, w *world.World, compound nbt.Compound) (int32, uuid.UUID, func(), bool)
}

type savedSpec[B any] struct {
	ofTag       func(*Server, *world.World, nbt.Compound) B
	summonOf    func(*Server, *world.World, nbt.Compound) B
	summonable  bool
	show        func(*Server, B)
	afterLoad   func(*Server, B)
	carry       func(*mobHerd, *Server, nbt.Compound, map[uuid.UUID]bool, B, *wakeResult)
	tag         func(B) *nbt.OrderedCompound
	skip        func(B) bool
	autosave    func(B) bool
	seated      bool
	gone        func(B) bool
	keep        func(B) bool
	keepDead    bool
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
func (b *savedBody[B, S]) loadable(id string) bool {
	return b.ofTag != nil && b.k.admitsType != nil && b.k.admitsType(id)
}

func (b *savedBody[B, S]) unseat(s *Server, body any) {
	if b.seated {
		s.stopSeatRiding(body)
	}
}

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

func (b *savedBody[B, S]) saveLock(s *Server) *sync.Mutex {
	if b.tag == nil {
		return nil
	}
	return b.k.lock(s)
}

func (b *savedBody[B, S]) sweep(s *Server, out []departure) []departure {
	k := b.k
	var dead *bool
	switch {
	case b.hasDead != nil:
		dead = b.hasDead(s)
		if !*dead && !k.chunks(s).AnyUnloaded() {
			return out
		}
	case b.keepDead:
		if k.trackWorldChunks {
			if !k.chunks(s).AnyUnloaded() {
				return out
			}
		} else if !anyInUnloaded(k.chunks(s), k.world) {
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
		if b.autosave != nil && !b.autosave(body) {
			continue
		}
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

func (b *savedBody[B, S]) scanUUIDs(s *Server, into map[uuid.UUID]bool) {
	mu := b.k.lock(s)
	mu.Lock()
	defer mu.Unlock()
	for _, body := range *b.k.list(s) {
		if b.live(body) {
			into[b.k.uuid(body)] = true
		}
	}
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

func (b *savedBody[B, S]) summon(s *Server, w *world.World, compound nbt.Compound) (int32, uuid.UUID, func(), bool) {
	var zero B
	if !b.summonable {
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

var savedKinds []savedKind

// Registration order decides the packets of a wake.
var wakeOrder []int

var minecartSlot int

var boatSaved, minecartSaved savedKind

var savedByType = map[string]savedKind{}

func init() {
	items := savedOf(&itemTracker, savedSpec[*itemEntity]{
		ofTag: itemOfTag,
		show:  (*Server).registerItem, hasDead: func(s *Server) *bool { return &s.itemHasDead },
		setList: (*Server).setItemsLocked, restore: (*Server).appendItemLocked, loadsOrigin: true,
		tag: itemTag,
		autosave: func(it *itemEntity) bool {
			if _, ok := registry.ItemName(it.item.Stack.ItemID); !ok {
				slog.Error("could not name an item entity's stack for its save", "item", it.item.Stack.ItemID)
				return false
			}
			return true
		},
	})
	arrows := savedOf(&arrowTracker, savedSpec[*arrowEntity]{
		ofTag: arrowOfTag, tag: arrowTag,
		show: (*Server).registerArrow, hasDead: func(s *Server) *bool { return &s.arrowHasDead },
		afterLoad: func(s *Server, it *arrowEntity) { it.arrow.OwnerID = s.resolveOwner(it.ownerUUID) },
	})
	thrown := savedOf(&thrownTracker, savedSpec[*thrownEntity]{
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
		ofTag: (*Server).cloudOfTag, tag: cloudTag, show: (*Server).registerCloud, keepDead: true,
		summonable: true,
		summonOf:   func(s *Server, w *world.World, c nbt.Compound) *cloudEntity { return s.buildCloudOfTag(w, c, false) },
	})
	fireworks := savedOf(&fireworkTracker, savedSpec[*fireworkEntity]{
		ofTag: (*Server).fireworkOfTag, tag: fireworkTag, show: (*Server).registerFirework, keepDead: true,
		summonable: true,
		afterLoad: func(s *Server, it *fireworkEntity) {
			it.ownerID = s.resolveOwner(it.ownerUUID)
			it.rocket.OwnerID = it.ownerID
		},
	})
	eyes := savedOf(&eyeTracker, savedSpec[*eyeEntity]{
		ofTag: (*Server).eyeOfTag, tag: eyeTag, show: (*Server).registerEye, keepDead: true, summonable: true,
	})
	fangs := savedOf(&fangsTracker, savedSpec[*fangsEntity]{
		ofTag: (*Server).fangsOfTag, tag: fangsTag, show: (*Server).registerFangs, keepDead: true, summonable: true,
	})
	bolts := savedOf(&boltTracker, savedSpec[*boltEntity]{})
	orbs := savedOf(&orbTracker, savedSpec[*orbEntity]{
		ofTag: orbOfTag, tag: orbTag, show: (*Server).registerOrb,
		hasDead: func(s *Server) *bool { return &s.orbHasDead },
	})
	tnts := savedOf(&tntTracker, savedSpec[*tntEntity]{
		ofTag: tntOfTag, tag: tntTag, show: (*Server).registerTNT, loadsOrigin: true,
		hasDead:   func(s *Server) *bool { return &s.tntHasDead },
		afterLoad: func(s *Server, it *tntEntity) { it.tnt.OwnerID = s.resolveOwner(it.ownerUUID) },
	})
	fallings := savedOf(&fallingTracker, savedSpec[*fallingEntity]{
		ofTag: fallingOfTag, tag: fallingTag, show: (*Server).registerFalling, loadsOrigin: true,
		hasDead: func(s *Server) *bool { return &s.fallingHasDead },
	})
	paintings := savedOf(&paintingTracker, savedSpec[*paintingEntity]{
		ofTag: paintingOfTag, tag: paintingTag, show: (*Server).registerPainting,
	})
	frames := savedOf(&frameTracker, savedSpec[*frameEntity]{
		ofTag: frameOfTag, tag: frameTag, show: (*Server).registerFrame,
		restore: (*Server).registerFrameLocked, leave: (*Server).removeFrameCellsLocked,
	})
	boats := savedOf(&boatTracker, savedSpec[*boatEntity]{
		ofTag: boatOfTag, tag: boatTag, show: (*Server).registerBoat, keepDead: true, loadsOrigin: true,
		carry: func(h *mobHerd, s *Server, c nbt.Compound, known map[uuid.UUID]bool, it *boatEntity, woken *wakeResult) {
			it.carriedPassengers = h.standVehicleRiders(s, c, known, vehicleSeat{boat: it}, woken)
		},
	})
	minecarts := savedOf(&minecartTracker, savedSpec[*minecartEntity]{
		ofTag: minecartOfTag, tag: minecartTag, show: (*Server).registerMinecart, keepDead: true, loadsOrigin: true,
		keep: func(it *minecartEntity) bool { return len(it.passengers) > 0 || it.boarding },
		carry: func(h *mobHerd, s *Server, c nbt.Compound, known map[uuid.UUID]bool, it *minecartEntity, woken *wakeResult) {
			it.carriedPassengers = h.standVehicleRiders(s, c, known, vehicleSeat{cart: it}, woken)
		},
	})
	stands := savedOf(&standTracker, savedSpec[*armorStandEntity]{
		ofTag: armorStandOfTag, tag: armorStandTag, show: (*Server).registerArmorStand, loadsOrigin: true,
		seated: true, hasDead: func(s *Server) *bool { return &s.standHasDead },
	})
	crystals := savedOf(&endCrystalTracker, savedSpec[*endCrystalEntity]{
		ofTag: endCrystalOfTag, tag: endCrystalTag, show: (*Server).registerEndCrystal, summonable: true,
	})
	mannequins := savedOf(&mannequinTracker, savedSpec[*mannequinEntity]{
		ofTag: mannequinOfTag, tag: mannequinTag, show: (*Server).registerMannequin, summonable: true, seated: true,
	})
	fixtures := savedOf(&fixtureTracker, savedSpec[*fixtureEntity]{
		ofTag: fixtureOfTag, gone: func(it *fixtureEntity) bool { return it.dead }, tag: fixtureTag, show: (*Server).registerFixture, seated: true,
	})
	savedKinds = []savedKind{items, arrows, thrown, clouds, fireworks, eyes, fangs, bolts, orbs, tnts, fallings,
		paintings, frames, boats, minecarts, stands, crystals, mannequins, fixtures}
	if len(savedKinds) != savedKindCount {
		panic("savedKindCount is out of step with savedKinds")
	}
	for i, k := range savedKinds {
		k.setSlot(i)
	}
	for _, k := range []savedKind{items, arrows, orbs, tnts, fallings, paintings, frames, boats, minecarts,
		stands, crystals, mannequins, fixtures, thrown, clouds, fireworks, eyes, fangs} {
		wakeOrder = append(wakeOrder, k.slot())
	}
	boatSaved, minecartSaved = boats, minecarts
	minecartSlot = minecarts.slot()
	for _, name := range registry.EntityTypes {
		for _, k := range savedKinds {
			if k.loadable(name) {
				savedByType[name] = k
				break
			}
		}
	}
}
