package server

import (
	"github.com/golem-mc/golem/plugin"
	"slices"
	"strconv"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const (
	itemPopSpeed   = entity.ItemPopSpeed
	itemPopScatter = entity.ItemPopScatter
)

type itemEntity struct {
	bodySeat
	item *entity.Item
	w    *world.World
	uuid uuid.UUID

	thrower uuid.UUID

	bodyTrack[struct{}]

	killed bool

	skipStep bool

	portal rules.EntityPortal

	tags nbt.StringSet

	custom customName

	spawnReason uint8
	look        entityLook

	sentFire bool

	sentFrozen int

	order uint64

	sectionOrder uint64
}

var itemTracker = trackedKind[*itemEntity, struct{}]{
	twinAt:  posTwin((*Server).itemTwinAt),
	setDead: func(it *itemEntity) { it.item.Dead, it.killed = true, true },
	hasDead: func(s *Server) *bool { return &s.itemHasDead },
	label:   "item",
	setPos: func(s *Server, it *itemEntity, to player.Position) {
		was := itemSectionOf(it)
		it.item.SetPos(to.X, to.Y+entity.ItemHalfSize, to.Z)
		s.reorderIfSectionChanged(it, itemSectionOf(it) != was)
		it.item.VX, it.item.VY, it.item.VZ = 0, 0, 0
		it.look.yaw, it.look.pitch = to.Yaw, to.Pitch
		if s.itemCols != nil {
			s.itemCols.add(it)
		}
	},
	vel:    func(it *itemEntity) (vx, vy, vz *float64) { return &it.item.VX, &it.item.VY, &it.item.VZ },
	ground: func(it *itemEntity) *bool { return &it.item.OnGround },
	portal: func(it *itemEntity) *rules.EntityPortal { return &it.portal },
	gatewaySet: func(s *Server, it *itemEntity, to player.Position) {
		was := itemSectionOf(it)
		it.item.SetPos(to.X, to.Y+entity.ItemHalfSize, to.Z)
		s.reorderIfSectionChanged(it, itemSectionOf(it) != was)
	},
	portalLift:       entity.ItemHalfSize,
	trackWorldChunks: true,

	admitsType:       func(typ string) bool { return typ == itemEntityID },
	invalidatePiston: func(dim *dimension) { dim.pistons.items.built = false },
	pistonBit:        pistonItems,

	rangeChunks:    registry.EntityTypeItem.Size().TrackingRange,
	interval:       registry.EntityTypeItem.Size().UpdateInterval,
	frozenSchedule: true,
	lock:           func(s *Server) *sync.Mutex { return &s.itemsMu },
	list:           func(s *Server) *[]*itemEntity { return &s.items },
	chunks:         func(s *Server) *entity.ChunkIndex[*itemEntity] { return &s.itemChunks },
	filing:         func(it *itemEntity) *entity.Filing { return &it.item.Filing },
	uuid:           func(it *itemEntity) uuid.UUID { return it.uuid },
	track:          func(it *itemEntity) *bodyTrack[struct{}] { return &it.bodyTrack },
	world:          func(it *itemEntity) *world.World { return it.w },
	id:             func(it *itemEntity) int32 { return it.item.ID },
	dead:           func(it *itemEntity) bool { return it.item.Dead },
	crossed:        func(_ *Server, it *itemEntity, _ player.Position) { it.item.VX, it.item.VY, it.item.VZ = 0, 0, 0 },
	box:            func(it *itemEntity) [6]float64 { return corners(it.item.BlastBox()) },
	pose: func(it *itemEntity) bodyPose {
		return bodyPose{x: it.item.X, y: it.item.Y - entity.ItemHalfSize, z: it.item.Z, onGround: it.item.OnGround}
	},
	pairing: itemPairing,
	seat:    (*itemEntity).riderSeat,
}

func init() { itemTracker.reappend = (*Server).appendItemLocked }

func canPickUp(c *client) bool {
	vitals := c.player.Vitals()
	return vitals.GameMode != protocol.GameModeSpectator && !vitals.Dead
}

const (
	pickupIndexDirect = 8
	pickupIndexSpan   = 8
)

// The index borrows the caller's client snapshot.
type pickupIndex struct {
	reach []entity.AABB

	eligible []bool
	grid     entity.BoxGrid

	indexed bool
}

var pickupIndexes = sync.Pool{New: func() any { return new(pickupIndex) }}

// Build with no locks held and release after use.
func newPickupIndex(clients []*client) *pickupIndex {
	ix := pickupIndexes.Get().(*pickupIndex)
	ix.reach, ix.eligible = ix.reach[:0], ix.eligible[:0]
	for _, c := range clients {
		ok := canPickUp(c)
		ix.eligible = append(ix.eligible, ok)
		box := entity.AABB{}
		if ok {
			box = c.pickupBox()
		}
		ix.reach = append(ix.reach, box)
	}
	ix.build()
	return ix
}

func (ix *pickupIndex) build() {
	ix.indexed = false
	if len(ix.reach) <= pickupIndexDirect {
		return
	}
	ix.grid.Reset()
	for _, box := range ix.reach {
		if ix.grid.SpansMore(box, pickupIndexSpan) {
			return
		}
	}
	for i, box := range ix.reach {
		if ix.eligible[i] {
			ix.grid.Add(int32(i), box)
		}
	}
	ix.indexed = true
}

func (ix *pickupIndex) release() {
	pickupIndexes.Put(ix)
}

func (ix *pickupIndex) candidate(it *itemEntity, clients []*client, from int) *itemPickup {
	box := entity.NewAABB(it.item.BlastBox())
	ok := func(i int32) bool {
		c := clients[i]
		return int(i) >= from && ix.eligible[i] && c.theWorld() == it.w && it.item.AllowsPickup(c.player.UUID) && ix.reach[i].Crosses(box)
	}
	if !ix.indexed || from > 0 {
		for i := from; i < len(clients); i++ {
			if ok(int32(i)) {
				return &itemPickup{collector: clients[i], entity: it, item: it.item.ID, next: i + 1}
			}
		}
		return nil
	}
	if i := ix.grid.First(box, ok); i >= 0 {
		return &itemPickup{collector: clients[i], entity: it, item: it.item.ID, next: int(i) + 1}
	}
	return nil
}

// Read each vehicle under its own lock, with no other vehicle lock held.
func (c *client) pickupBox() entity.AABB {
	s := c.srv
	pos := c.player.Position()
	dims := c.dims(c.player.Appearance().Pose)
	var vehicle entity.AABB
	switch {
	case c.vehicle.Load() != nil:
		it := c.vehicle.Load()
		s.boatsMu.Lock()
		vehicle = entity.NewAABB(it.boat.BlastBox())
		s.boatsMu.Unlock()
	case c.minecart.Load() != nil:
		it := c.minecart.Load()
		s.minecartsMu.Lock()
		vehicle = entity.NewAABB(it.cart.BlastBox())
		s.minecartsMu.Unlock()
	case c.mount.Load() != nil:
		ent := c.mount.Load()
		s.mobsMu.Lock()
		vehicle = entity.NewAABB(ent.mob.BlastBox())
		s.mobsMu.Unlock()
	case c.cushion.Load() != nil:
		vehicle = entity.NewAABB(s.fixtureBox(c.cushion.Load()))
	}
	return entity.PlayerTouchBox(pos.X, pos.Y, pos.Z, dims.Width, dims.Height, vehicle)
}

const motionThreshold = 1e-7

type itemPickup struct {
	collector *client
	entity    *itemEntity
	item      int32

	next int
}

type itemMetadataUpdate struct {
	it       *itemEntity
	metadata []byte
	watchers []uuid.UUID
}

type cellSpot struct {
	w       *world.World
	x, y, z int32
}

func appendCells(list []cellSpot, w *world.World, cells [][3]int32) []cellSpot {
	for _, c := range cells {
		list = append(list, cellSpot{w, c[0], c[1], c[2]})
	}
	return list
}

func (s *Server) setItemStepDeferral(deferSteps bool) {
	s.lockTick(&s.itemsMu)
	s.deferItemSteps = deferSteps
	s.unlockTick(&s.itemsMu)
}

type itemTickList struct {
	live []*itemEntity
	slot []int
}

var itemTickLists = sync.Pool{New: func() any { return new(itemTickList) }}

var itemNeighbours = sync.Pool{New: func() any {
	return newBodyNear(entity.ItemMergeReach, func(it *entity.Item) (float64, float64) { return it.X, it.Z })
}}

func (s *Server) setItemSeat(it *itemEntity, x, y, z float64) {
	was := itemSectionOf(it)
	it.item.SetPos(x, y+entity.ItemHalfSize, z)
	s.reorderIfSectionChanged(it, itemSectionOf(it) != was)
	if s.itemCols != nil {
		s.itemCols.add(it)
	}
}

func (s *Server) reseatItem(it *itemEntity, mount *bodyMount, oldX, oldY, oldZ float64) {
	seat := mount.itemSeat
	if seat.ref == nil || it.mount.Load() != mount {
		return
	}
	if vehicle, ok := seat.ref.(*itemEntity); ok {
		if vehicle.item.Dead {
			return
		}
		seat.x, seat.y, seat.z = vehicle.item.X, vehicle.item.Y+entity.ItemHalfSize, vehicle.item.Z
	}
	y := seat.y + entity.ItemHalfSize
	if seat.x != oldX || y != oldY || seat.z != oldZ {
		s.setItemSeat(it, seat.x, seat.y, seat.z)
		itemTracker.markTeleportedLocked(s, it)
	} else if it.item.X != oldX || it.item.Z != oldZ {
		it.item.SetPos(oldX, oldY, oldZ)
	} else {
		it.item.Y = oldY
	}
}

// Take the item lock below the player lock and outside the movement pass's other locks.
func (s *Server) tickItems() {
	s.lockTick(&s.itemsMu)
	s.deferItemSteps = false
	none := len(s.items) == 0
	s.unlockTick(&s.itemsMu)
	if none {
		return
	}
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	watchers := make([]trackingWatcher, len(clients))
	for i, c := range clients {
		pos := c.player.Position()
		watchers[i] = trackingWatcher{c: c, x: pos.X, z: pos.Z, chunkRadius: c.chunkRadius()}
	}

	pickups := newPickupIndex(clients)
	defer pickups.release()
	near := nearbyTracking(watchers)
	defer near.release()

	var (
		out        trackSends
		candidates []*itemPickup

		despawns = make(map[*world.World][]int32)

		announced = make(map[*itemEntity]bool)

		merges []itemMetadataUpdate
	)

	var travels []portalTravel[*itemEntity]
	var gates []gatewayTouch
	asks := s.newItemAsks()

	// Read colliders before the item lock so it never nests with the boat or mob locks.
	colliders := s.collidersByWorld(itemCollisions, moversOf(s, &s.itemsMu, &s.items, func(it *itemEntity) (*world.World, float64, float64) { return it.w, it.item.X, it.item.Z }))
	gate := s.newEntityGate()
	var held []*itemEntity
	defer func() { itemTracker.dormantPass(s, held) }()
	s.lockTick(&s.itemsMu)
	portalAlive := s.items[:0]
	for _, it := range s.items {
		if it.item.Dead {
			itemTracker.unfile(it)
			continue // a pickup consumed it last tick
		}
		if it.skipStep {
			portalAlive = append(portalAlive, it)
			continue
		}
		if it.riding() {
			portalAlive = append(portalAlive, it)
			continue
		}
		if itemTracker.portalStep(s, gate, it, portalCooldownTicks, &gates, &travels) {
			continue
		}
		portalAlive = append(portalAlive, it)
	}
	s.setItemsLocked(portalAlive)

	list := itemTickLists.Get().(*itemTickList)
	list.live = slices.Grow(list.live, len(s.items))
	list.slot = slices.Grow(list.slot, len(s.items))
	neighbours := make(map[*world.World]*bodyNear[*entity.Item])
	for _, it := range s.items {
		if it.item.Dead {
			continue
		}
		n := neighbours[it.w]
		if n == nil {
			n = itemNeighbours.Get().(*bodyNear[*entity.Item])
			neighbours[it.w] = n
		}
		list.live = append(list.live, it)
		list.slot = append(list.slot, n.add(it.item))
		asks.watch(it)
	}

	alive := s.items[:0]
	type itemSound struct {
		w *world.World
		outbound
	}
	var sounds []itemSound
	type itemGameEvent struct {
		w       *world.World
		event   rules.GameEvent
		x, y, z float64
		dampens bool
	}
	var gameEvents []itemGameEvent
	var bodyLandings []bodyLanding
	var spills []itemSpill
	var bubbles []bubbleSurface
	var cauldrons []cellSpot
	var ores []cellSpot
	var flakes []snowflakeSpot
	for k, it := range list.live {
		if it.item.Dead {
			itemTracker.unfile(it)
			continue // a merge took it into a neighbour earlier in the pass
		}
		if it.skipStep {
			it.skipStep = false
			alive = append(alive, it)
			if it.item.PickupDue() {
				if p := pickups.candidate(it, clients, 0); p != nil {
					candidates = append(candidates, p)
				}
			}
			continue
		}
		if pos := (world.ChunkPos{X: world.ChunkOf(it.item.X), Z: world.ChunkOf(it.item.Z)}); !it.w.ChunkLoaded(pos) || !gate.ticks(it.w, it.item.X, it.item.Z) {
			held = append(held, it)
			alive = append(alive, it)
			continue
		}
		body := itemTracker.body(it)
		mt := body.schedule(it.item.TakeSync())
		var motion []byte
		if mt.gate && !mt.rotationOnly && it.motionDue(it.item.VX, it.item.VY, it.item.VZ, true) {
			motion = entityVelocityPayload(it.item.ID, it.item.VX, it.item.VY, it.item.VZ)
		}
		for _, i := range body.watchers(near) {
			wh := watchers[i]
			c := wh.c
			if c.theWorld() != it.w {
				continue // a player of another dimension never sees it move
			}
			was, seen := body.settle(c, wh.x, wh.z, wh.chunkRadius, &out)
			if !seen || !mt.gate {
				continue
			}
			if motion != nil {
				out.moves.add(c, outbound{id: protocol.IDPlaySetEntityMotion, data: motion})
			}
			body.moveTold(was, c, mt, &out)
		}
		n := neighbours[it.w]
		asks.hearHurts(it)
		var events []entity.ItemEvent
		w := colliders[it.w]
		mount := it.mount.Load()
		var oldX, oldY, oldZ float64
		if mount != nil {
			oldX, oldY, oldZ = it.item.X, it.item.Y, it.item.Z
			if indexed, ok := w.(*mobCollisionWorld); ok {
				w = indexed.forItem(mount.itemCollisionRoot)
			}
			events = it.item.RideTick(w, n.query)
		} else {
			events = it.item.Step(w, n.query)
			s.reorderIfSectionChanged(it, it.item.CrossedSection)
		}
		it.item.HurtAsk = nil
		if fall := it.item.LandedFall; fall > 0 {
			it.item.LandedFall = 0
			bodyLandings = append(bodyLandings, bodyLanding{w: it.w, x: it.item.X, y: it.item.Y - entity.ItemHalfSize, z: it.item.Z,
				halfWidth: entity.ItemHalfSize, dampens: dampensVibrations(it.item.Stack)})
		}
		for _, ev := range events {
			switch ev.Kind {
			case entity.ItemBurned:
				sounds = append(sounds, itemSound{w: it.w, id: protocol.IDPlaySoundEffect,
					data: s.burnSound(protocol.SoundCategoryAmbient, it.item.X, it.item.Y-entity.ItemHalfSize, it.item.Z)})
			case entity.ItemExtinguished:
				sounds = append(sounds, itemSound{w: it.w, id: protocol.IDPlaySoundEffect,
					data: s.extinguishSound(protocol.SoundCategoryAmbient, it.item.X, it.item.Y-entity.ItemHalfSize, it.item.Z)})
			case entity.ItemSplashed:
				sounds = append(sounds, itemSound{w: it.w, id: protocol.IDPlaySoundEffect,
					data: soundEffectIDAt(registry.SoundEntityGenericSplash, protocol.SoundCategoryAmbient,
						it.item.X, it.item.Y-entity.ItemHalfSize, it.item.Z, ev.Volume, ev.Pitch)})
				gameEvents = append(gameEvents, itemGameEvent{it.w, rules.GameEventSplash, it.item.X, it.item.Y - entity.ItemHalfSize, it.item.Z, dampensVibrations(it.item.Stack)})
			case entity.ItemHurt:
				gameEvents = append(gameEvents, itemGameEvent{it.w, rules.GameEventEntityDamage, it.item.X, it.item.Y - entity.ItemHalfSize, it.item.Z, dampensVibrations(it.item.Stack)})
			case entity.ItemBounced:
				gameEvents = append(gameEvents, itemGameEvent{it.w, rules.GameEventBounce, it.item.X, it.item.Y - entity.ItemHalfSize, it.item.Z, dampensVibrations(it.item.Stack)})
			case entity.ItemDousedCauldron:
				cauldrons = append(cauldrons, cellSpot{it.w, ev.X, ev.Y, ev.Z})
			case entity.ItemSteppedOnRedstoneOre:
				ores = append(ores, cellSpot{it.w, ev.X, ev.Y, ev.Z})
			case entity.ItemBubbleSurface:
				bubbles = append(bubbles, bubbleSurface{it.w, ev.X, ev.Y, ev.Z})
			case entity.ItemSnowflake:
				flakes = append(flakes, snowflakeSpot{it.w, it.item.X, float64(ev.Y + 1), it.item.Z})
			case entity.ItemDestroyed:
				if announced[it] {
					continue
				}
				announced[it] = true
				if asks.hasHurts(it) {
					continue // the listeners decide whether the lethal hurt stands
				}
				despawns[it.w] = append(despawns[it.w], it.item.ID)
				s.entityDestroyed(it.uuid)
				spills = append(spills, spillOf(it))
			}
		}
		if it.item.Dead {
			if asks.hasHurts(it) {
				alive = append(alive, it)
			} else {
				itemTracker.unfile(it)
			}
			continue
		}

		// Later merge scans must see this rider back in its seat.
		if mount != nil {
			s.reseatItem(it, mount, oldX, oldY, oldZ)
		}
		n.moved(list.slot[k])
		if fire := itemFireDelta(it); fire != nil {
			merges = append(merges, itemMetadataUpdate{it: it, metadata: fire, watchers: trackedWatchers(it.tracked)})
		}
		claimed := false
		if it.item.PickupDue() {
			if p := pickups.candidate(it, clients, 0); p != nil {
				candidates = append(candidates, p)
				claimed = true
			}
		}
		if !claimed && it.item.ShouldDespawn() {
			if asks.despawn(it) {
				alive = append(alive, it)
				continue
			}
			despawns[it.w] = append(despawns[it.w], it.item.ID)
			s.entityDestroyedBy(it.uuid, plugin.RemoveDespawn)
			itemTracker.unfile(it)
			continue
		}
		alive = append(alive, it)
	}
	for _, it := range list.live {
		if it.item.Dead && !announced[it] {
			s.itemHasDead = s.itemHasDead || s.itemChunks.Contains(&it.item.Filing)
			despawns[it.w] = append(despawns[it.w], it.item.ID)
			s.entityDestroyedBy(it.uuid, plugin.RemoveMerge)
			announced[it] = true
		}
		if !it.item.Dead && it.item.TakeMerge() {
			update := itemMetadataUpdate{it: it, metadata: itemMetadataPayload(it)}
			for id := range it.tracked.all() {
				update.watchers = append(update.watchers, id)
			}
			merges = append(merges, update)
		}
	}
	s.setItemsLocked(alive)
	s.unlockTick(&s.itemsMu)
	clear(list.live)
	list.live = list.live[:0]
	list.slot = list.slot[:0]
	itemTickLists.Put(list)
	for _, n := range neighbours {
		n.reset()
		itemNeighbours.Put(n)
	}
	s.resolveItemAsks(asks, despawns, &merges, &spills)

	out.send()
	for w, ids := range despawns {
		s.broadcastWorld(w, protocol.IDPlayRemoveEntities, removeEntitiesPayload(ids))
	}
	s.sendItemMetadata(merges)
	s.spillContents(spills)
	for _, sound := range sounds {
		s.broadcastWorld(sound.w, sound.id, sound.data)
	}
	for _, g := range gameEvents {
		s.gameEvent(g.w, g.event, g.x, g.y, g.z, rules.GameEventContext{Dampens: g.dampens})
	}
	s.runBodyLandings(bodyLandings)
	for _, c := range cauldrons {
		s.cauldronDoused(c.w, c.x, c.y, c.z)
	}
	for _, o := range ores {
		s.lightRedstoneOre(o.w, o.x, o.y, o.z)
	}
	applyEach(s, bubbles, (*Server).sendBubbleSurface)
	s.rollSnowflakes(flakes)

	s.touchGateways(gates)
	for _, tr := range travels {
		itemTracker.crossPortalStanding(s, tr.it, tr.kind, func(to *dimension, spot world.SpawnPos) *itemEntity {
			return s.itemTwinAt(tr.it, to, standingAt(spot))
		}, s.registerItem)
	}

	s.giveItemPickups(candidates, pickups, clients)
}

func (s *Server) tickItemPickups() {
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	pickups := newPickupIndex(clients)
	defer pickups.release()
	var candidates []*itemPickup
	s.lockTick(&s.itemsMu)
	for _, it := range s.items {
		if it.item.Dead || !it.item.PickupDue() {
			continue
		}
		if p := pickups.candidate(it, clients, 0); p != nil {
			candidates = append(candidates, p)
		}
	}
	s.unlockTick(&s.itemsMu)
	s.giveItemPickups(candidates, pickups, clients)
}

func (s *Server) giveItemPickups(candidates []*itemPickup, pickups *pickupIndex, clients []*client) {
	for _, p := range candidates {
		for p != nil && s.tryItemPickup(p) && p.next < len(clients) {
			it, next := p.entity, p.next
			p = nil
			s.itemsMu.Lock()
			if s.canClaimItemLocked(it) && it.item.PickupDue() {
				p = pickups.candidate(it, clients, next)
			}
			s.itemsMu.Unlock()
		}
	}
}

func (s *Server) tryItemPickup(p *itemPickup) bool {
	it := p.entity
	c := p.collector
	if c.theWorld() != it.w || !canPickUp(c) {
		return true
	}
	s.itemsMu.Lock()
	live := s.canClaimItemLocked(it)
	s.itemsMu.Unlock()
	if !live {
		return false
	}
	take, ok := c.pluginPickup(it)
	if !ok {
		return true
	}
	s.itemsMu.Lock()
	rest := int32(0)
	var given protocol.ItemStack
	claimed := s.canClaimItemLocked(it)
	thrower := it.thrower
	if claimed {
		given = it.item.Stack
		if take > 0 && take < given.Count {
			rest, given.Count = given.Count-take, take
		}
		it.item.Stack.Count = 0
		it.item.Dead = true
	}
	s.itemsMu.Unlock()
	if !claimed {
		return false // gone between the find and the claim
	}
	if s.pickupSeam != nil {
		s.pickupSeam(p.item)
	}

	var left int32
	var slots [][]byte
	var visible bool
	c.player.Inventory(func(inv *player.Inventory) {
		var changed []int
		left, changed = inv.Add(given)
		for _, slot := range changed {
			slots = append(slots, playerWindowSlotOf(inv, slot))
			visible = visible || player.VisibleSlot(inv, slot)
		}
	})

	if c.player.GameMode() == protocol.GameModeCreative {
		left = 0
	}
	count := given.Count - left
	consumed := left == 0 && rest == 0

	s.itemsMu.Lock()
	it.item.Stack.Count = left + rest
	it.item.Dead = consumed || it.killed
	s.itemHasDead = s.itemHasDead || it.item.Dead
	remains := !it.item.Dead
	s.itemsMu.Unlock()
	if count == 0 {
		return remains
	}
	for _, slot := range slots {
		c.send(protocol.IDPlayContainerSlot, slot)
	}
	if visible {
		c.equipmentDue.Store(true)
	}
	if left > 0 {
		return remains
	}
	c.awardItemStat(registry.StatTypePickedUp, given.ItemID, given.Count)
	s.itemsMu.Lock()
	watchers := trackedWatchers(it.tracked)
	s.itemsMu.Unlock()
	s.tellPickup(it.w, watchers, c, pickupItemPayload(p.item, c.player.EntityID, count))
	if consumed {
		s.entityDestroyedBy(it.uuid, plugin.RemovePickup)
		s.broadcastWorld(it.w, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{p.item}))
	}
	s.thrownItemPickedUpAdvancements(it.w, thrower, given, c, advancement.Entity{Loot: c.LootEntity})
	return remains
}

func (s *Server) canClaimItemLocked(it *itemEntity) bool {
	return !it.item.Dead && s.itemChunks.Contains(&it.item.Filing)
}

func (s *Server) spawnItem(w *world.World, stack protocol.ItemStack, x, feetY, z, vx, vy, vz float64, pickupDelay int) *itemEntity {
	it := s.newItemEntity(w, stack, x, feetY, z, vx, vy, vz, pickupDelay)
	s.registerFreshItem(it)
	return it
}

func (s *Server) newItemEntity(w *world.World, stack protocol.ItemStack, x, feetY, z, vx, vy, vz float64, pickupDelay int) *itemEntity {
	id := s.nextEntity()
	return &itemEntity{
		item:   entity.NewItem(id, stack, x, feetY+entity.ItemHalfSize, z, vx, vy, vz, pickupDelay, s.entitySeed(id)),
		uuid:   uuid.New(),
		w:      w,
		sentVX: vx, sentVY: vy, sentVZ: vz,
	}
}

// Hold the player-list and item locks together so joining clients pair only once.
func (s *Server) registerItem(it *itemEntity) {
	s.registerItems(it.w, []*itemEntity{it}, true)
}

func (s *Server) registerItems(w *world.World, its []*itemEntity, show bool) {
	s.placeItems(w, its, show, true)
}

func (s *Server) placeItems(w *world.World, its []*itemEntity, show, add bool) {
	s.mu.RLock()
	type watcher struct {
		c           *client
		x, z        float64
		chunkRadius int32
	}
	watchers := make([]watcher, 0, len(s.clients))
	for _, c := range s.clients {
		if !show || c.theWorld() != w {
			continue
		}
		pos := c.player.Position()
		watchers = append(watchers, watcher{c: c, x: pos.X, z: pos.Z, chunkRadius: c.chunkRadius()})
	}

	s.itemsMu.Lock()
	shown := make(map[*client][]outbound)
	var order []*client
	for _, it := range its {
		if add {
			it.skipStep = it.skipStep || s.deferItemSteps
			s.appendItemLocked(it)
		}
		body := itemTracker.body(it)
		var pairing []outbound
		for _, wh := range watchers {
			if !inTrackingRange(wh.x, wh.z, it.item.X, it.item.Z, registry.EntityTypeItem.Size().TrackingRange, int(s.entityBroadcastRange.Load()), wh.chunkRadius) {
				continue
			}
			body.mark(wh.c)
			if pairing == nil {
				pairing = itemPairing(it)
			}
			if _, ok := shown[wh.c]; !ok {
				order = append(order, wh.c)
			}
			shown[wh.c] = append(shown[wh.c], pairing...)
		}
	}
	s.itemsMu.Unlock()
	s.mu.RUnlock()

	for _, c := range order {
		c.sendAllIn(w, shown[c])
	}
}

func itemPairing(it *itemEntity) []outbound {
	return it.seatPairing(spawnAndMetadata(spawnItemPayload(it), itemMetadataPayload(it)))
}

type itemSpill struct {
	w       *world.World
	stack   protocol.ItemStack
	x, y, z float64
}

func spillOf(it *itemEntity) itemSpill {
	return itemSpill{w: it.w, stack: it.item.Stack, x: it.item.X, y: it.item.Y - entity.ItemHalfSize, z: it.item.Z}
}

func (s *Server) spillContents(spills []itemSpill) {
	for _, sp := range spills {
		_, isBlock := registry.Item(sp.stack.ItemID).Block()
		for _, inner := range rules.DestroyedContents(sp.stack, isBlock) {
			if inner.Empty() {
				continue
			}
			vx, vy, vz := entity.PopVelocity(s.popRng)
			s.spawnItem(sp.w, inner, sp.x, sp.y, sp.z, vx, vy, vz, 0)
		}
	}
}

func (s *Server) spawnBlockDrop(w *world.World, x, y, z int32, stack protocol.ItemStack) {
	if !w.BoolRule(world.RuleBlockDrops) {
		return
	}
	px, py, pz := entity.BlockDropSpot(s.popRng, x, y, z)
	vx, vy, vz := entity.PopVelocity(s.popRng)
	s.spawnItem(w, stack, px, py, pz, vx, vy, vz, entity.BreakPickupDelay)
}

func (s *Server) spawnHangingDrop(w *world.World, dir int32, centreX, centreY, centreZ float64, stack protocol.ItemStack) {
	vx, vy, vz := entity.PopVelocity(s.popRng)
	x, y, z := entity.HangingDropSpot(dir, centreX, centreY, centreZ)
	s.spawnItem(w, stack, x, y, z, vx, vy, vz, entity.BreakPickupDelay)
}

func (s *Server) spawnItemAtFeet(w *world.World, stack protocol.ItemStack, x, y, z float64) {
	s.registerFreshItem(s.newItemAtFeet(w, stack, x, y, z))
}

func (s *Server) newItemAtFeet(w *world.World, stack protocol.ItemStack, x, y, z float64) *itemEntity {
	vx, vy, vz := entity.PopVelocity(s.popRng)
	return s.newItemEntity(w, stack, x, y, z, vx, vy, vz, entity.BreakPickupDelay)
}

func (s *Server) spawnJukeboxRecord(w *world.World, x, y, z int32, stack protocol.ItemStack) {
	s.spawnPoppedItem(w, x, y, z, stack)
}

func (s *Server) spawnPoppedItem(w *world.World, x, y, z int32, stack protocol.ItemStack) {
	px, py, pz, vx, vy, vz := entity.PoppedItem(s.popRng, x, y, z)
	s.spawnItem(w, stack, px, py, pz, vx, vy, vz, entity.BreakPickupDelay)
}

func (s *Server) spawnBlockDropFromFace(w *world.World, x, y, z int32, face int32, stack protocol.ItemStack) {
	if !w.BoolRule(world.RuleBlockDrops) {
		return
	}
	px, py, pz, vx, vy, vz := entity.FaceDrop(s.popRng, x, y, z, face)
	s.spawnItem(w, stack, px, py, pz, vx, vy, vz, entity.BreakPickupDelay)
}

func decoratedPotSherds(sherds nbt.Compound) []protocol.ItemStack {
	sides, ok := registry.PotDecorationsOf(sherds)
	if !ok {
		return nil
	}
	drops := make([]protocol.ItemStack, 0, 4)
	for _, i := range [4]int{1, 0, 3, 2} {
		if !sides[i].Empty() {
			drops = append(drops, sides[i])
		}
	}
	return drops
}

func (s *Server) spillContainer(w *world.World, x, y, z int32, stacks []protocol.ItemStack) {
	s.dropMu.Lock()
	defer s.dropMu.Unlock()
	for _, p := range entity.Spill(s.dropRng, x, y, z, stacks) {
		s.spawnItem(w, p.Stack, p.X, p.Y, p.Z, p.VX, p.VY, p.VZ, 0)
	}
}

func (c *client) throwItem(stack protocol.ItemStack) {
	c.dropItem(stack, nil, false, entity.ThrownPickupDelay, uuid.Nil, false)
}

func (c *client) throwFromHand(stack protocol.ItemStack, restore func()) {
	gated := restore != nil && c.pluginListening(pluginruntime.PlayerDropItem)
	it := c.dropItem(stack, nil, false, entity.ThrownPickupDelay, c.player.UUID, gated)
	if gated {
		if !c.pluginDrop(it) {
			itemTracker.kill(c.srv, it)
			restore()
			return
		}
		c.srv.placeItems(it.w, []*itemEntity{it}, true, false)
	}
	c.awardItemStat(registry.StatTypeDropped, stack.ItemID, stack.Count)
	c.awardStat(player.Custom(registry.CustomStatDrop), 1)
}

func (c *client) dropItem(stack protocol.ItemStack, target *uuid.UUID, fake bool, pickupDelay int, thrower uuid.UUID, hidden bool) *itemEntity {
	pos := c.player.Position()
	vx, vy, vz := entity.ThrowVelocity(pos.Yaw, pos.Pitch, c.ownDice())
	it := c.srv.newItemEntity(c.theWorld(), stack,
		pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight-entity.ThrowSpawnBelow, pos.Z,
		vx, vy, vz,
		pickupDelay)
	it.item.Target = target
	it.thrower = thrower
	if fake {
		it.item.MakeFake()
	}
	c.srv.registerItems(it.w, []*itemEntity{it}, !hidden)
	c.srv.itemsSpawned(plugin.SpawnDefault, it)
	return it
}

func containerOf(be *world.BlockEntity) []protocol.ItemStack {
	if be == nil {
		return nil
	}
	var slots []protocol.ItemStack
	be.Use(func(b *world.BlockEntity) {
		slots = make([]protocol.ItemStack, len(b.Slots))
		copy(slots, b.Slots)
	})
	for len(slots) > 0 && slots[len(slots)-1].Empty() {
		slots = slots[:len(slots)-1]
	}
	if len(slots) == 0 {
		return nil
	}
	return slots
}

func customNameOf(be *world.BlockEntity) *protocol.Text {
	if be == nil {
		return nil
	}
	var name *protocol.Text
	be.Use(func(b *world.BlockEntity) { name = b.CustomName })
	return name
}

func (s *Server) rollBlockLoot(w *world.World, x, y, z int32, state uint16, ctx *rules.LootContext) {
	s.rollBlockLootLater(w, x, y, z, state, ctx, nil)()
}

func (s *Server) rollBlockLootLater(w *world.World, x, y, z int32, state uint16, ctx *rules.LootContext, loot *brokenLoot) func() {
	block := registry.BlockOf(state)
	stacks := rules.RollLoot(rules.BlockLootTable(block), ctx, s.lootRng)
	if loot != nil {
		return func() {
			if loot.items {
				if loot.event != nil {
					stacks = loot.event(stacks)
				}
				for _, stack := range stacks {
					s.spawnBlockDrop(w, x, y, z, stack)
				}
			}
			if loot.experience > 0 {
				s.spawnOrbs(w, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, loot.experience)
			}
		}
	}
	return func() { s.spawnBlockLoot(w, x, y, z, block, ctx.Tool, stacks) }
}

func (s *Server) spawnBlockLoot(w *world.World, x, y, z int32, block registry.Block, tool rules.LootTool, stacks []protocol.ItemStack) {
	for _, stack := range stacks {
		s.spawnBlockDrop(w, x, y, z, stack)
	}
	if !w.BoolRule(world.RuleBlockDrops) {
		return
	}
	if amount := rules.BlockBreakExperience(block, tool, s.levelRng); amount > 0 {
		s.spawnOrbs(w, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, amount)
	}
}

func (c *client) dropBrokenBlock(x, y, z int32, state uint16, held protocol.ItemStack, loot *brokenLoot) func() {
	if state == airBlockState || c.player.GameMode() == protocol.GameModeCreative {
		return nil
	}
	if !rules.HasCorrectToolForDrops(held, registry.BlockOf(state)) {
		return nil
	}
	w := c.theWorld()
	be := w.BlockEntity(x, y, z)
	ctx := c.srv.brokenBlockLootContext(w, x, y, z, state, customNameOf(be))
	ctx.Container = containerOf(be)
	ctx.Tool = rules.ToolOf(held)
	ctx.This = c.LootEntity()
	roll := c.srv.rollBlockLootLater(w, x, y, z, state, &ctx, loot)
	if !rules.IsInfestedBlock(registry.BlockOf(state)) || !rules.InfestationSpawns(ctx.Tool) {
		return roll
	}
	return func() {
		roll()
		c.srv.spawnInfestation(w, x, y, z)
	}
}

func (c *client) dropCreativeShulkerBox(x, y, z int32, state uint16) {
	if !registry.BlockOf(state).IsShulkerBox() {
		return
	}
	w := c.theWorld()
	be := w.BlockEntity(x, y, z)
	ctx := c.srv.brokenBlockLootContext(w, x, y, z, state, customNameOf(be))
	ctx.Container = containerOf(be)
	if len(ctx.Container) == 0 {
		return
	}
	for _, stack := range rules.RollLoot(rules.BlockLootTable(registry.BlockOf(state)), &ctx, c.srv.lootRng) {
		c.srv.spawnItemAtFeet(w, stack, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5)
	}
}

func (c *client) dropCreativeHive(x, y, z int32, state uint16) {
	w := c.theWorld()
	if !registry.BlockOf(state).InTag(registry.TagIDBeehives) || !w.BoolRule(world.RuleBlockDrops) {
		return
	}
	level, _ := registry.StateInt(state, registry.PropHoneyLevel)
	if len(hiveBees(w, x, y, z).Items) == 0 && level == 0 {
		return
	}
	itemID, ok := registry.CloneItem(state)
	if !ok {
		return
	}
	stack := protocol.ItemStack{ItemID: itemID, Count: 1}
	if components, ok := w.ItemComponentsAt(x, y, z); ok && components.Bees != nil {
		stack.SetBees(components.Bees)
	}
	registry.SetStackBlockState(&stack, nbt.Compound{"honey_level": nbt.String(strconv.Itoa(level))})
	c.srv.spawnItemAtFeet(w, stack, float64(x), float64(y), float64(z))
}

func (s *Server) breakLootContext(w *world.World, x, y, z int32, state uint16, customName *protocol.Text, components world.ItemComponents) rules.LootContext {
	ctx := rules.LootContext{
		BlockState: state,
		HasBlock:   true,

		BlockAt: func(dx, dy, dz int32) uint16 { return w.BlockAt(x+dx, y+dy, z+dz) },
		Level:   s.lootLevelAtBlock(w, x, y, z),
	}
	setBlockLootComponents(&ctx, w, x, y, z, customName, components)
	return ctx
}

func setBlockLootComponents(ctx *rules.LootContext, w *world.World, x, y, z int32, customName *protocol.Text, components world.ItemComponents) {
	var scratch protocol.ItemStack
	if components.Profile != nil {
		scratch.SetProfile(*components.Profile)
	}
	if components.NoteBlockSound != "" {
		scratch.SetNoteBlockSound(components.NoteBlockSound)
	}
	if len(components.BannerPatterns) > 0 {
		scratch.SetBannerPatterns(components.BannerPatterns)
	}
	if len(components.Bees) > 0 {
		scratch.SetBees(components.Bees)
	}
	if customName == nil {
		customName = components.CustomName
	}
	ctx.Container, ctx.CustomName, ctx.Components = components.Container, customName, scratch.Raw
	ctx.Lock, ctx.ContainerLoot = components.Lock, components.ContainerLoot
	ctx.Dynamic = nil
	if registry.BlockOf(ctx.BlockState) == registry.BlockDecoratedPot {
		var sherds nbt.Compound
		if be := w.BlockEntity(x, y, z); be != nil {
			be.Use(func(b *world.BlockEntity) {
				if b.Sherds != nil {
					sherds = b.Sherds.Entries()
				}
			})
		}
		ctx.Dynamic = map[string][]protocol.ItemStack{"minecraft:sherds": decoratedPotSherds(sherds)}
		if sides := world.PotDecorationsPatch(sherds); sides != nil {
			var scratch protocol.ItemStack
			scratch.SetPotDecorations(*sides)
			ctx.Components = append(slices.Clone(ctx.Components), scratch.Raw...)
		}
	}
}

func (s *Server) brokenBlockLootContext(w *world.World, x, y, z int32, state uint16, customName *protocol.Text) rules.LootContext {
	components, tag := brokenBlockEntity(w, x, y, z)
	ctx := s.breakLootContext(w, x, y, z, state, customName, components)
	ctx.BlockEntity, ctx.Extra = tag, components.Extra
	return ctx
}

func (c *client) dropHeld(wholeStack bool) error {
	var slot int
	var left, taken, held protocol.ItemStack
	c.player.Inventory(func(inv *player.Inventory) {
		slot = player.HotbarSlot + int(inv.Selected)
		held = inv.Slots[slot]
		if held.Empty() {
			return
		}
		taken = held
		if !wholeStack {
			taken.Count = 1
		}
		left = held
		left.Count = held.Count - taken.Count
		inv.Set(slot, left)
	})
	if taken.Empty() {
		c.attackStrengthTicks.Store(0)
		return nil
	}
	var payload []byte
	c.player.Inventory(func(inv *player.Inventory) {
		payload = inv.WindowSlot(playerWindowID, int32(slot), left)
	})
	if err := c.writePacket(protocol.IDPlayContainerSlot, "set container slot", payload); err != nil {
		return err
	}
	c.broadcastEquipment()
	if app := c.player.Appearance(); left.Empty() && app.Eating && app.EatingHand != protocol.HandOff {
		c.stopUsingItem()
	}
	c.srv.broadcastExcept(c, protocol.IDPlaySwingAnimation, swingArm(c.player, protocol.HandMain))
	c.throwFromHand(taken, func() {
		c.player.Inventory(func(inv *player.Inventory) { inv.Set(slot, held) })
		c.resyncHand(protocol.HandMain)
	})
	c.attackStrengthTicks.Store(0)
	return nil
}

type itemUseKind uint8

const (
	useInAir itemUseKind = iota
	useOnBlock
	finishMeal
)

type itemUseChange struct {
	spent, wear     int32
	consumed        bool
	container       *protocol.ItemStack
	finishVibration bool
}

func (u *itemUseChange) fill(result protocol.ItemStack) {
	u.spent++
	u.container = &result
}

func (u itemUseChange) pending() bool {
	return u.spent != 0 || u.wear != 0 || u.consumed
}

func (c *client) finishItemUse(hand int32, before protocol.ItemStack, change itemUseChange, kind itemUseKind, applyComponents bool) (used protocol.ItemStack) {
	if applyComponents {
		defer c.startUseCooldown(before)
	}
	if c.player.GameMode() == protocol.GameModeCreative && (applyComponents || (!change.consumed && change.spent == 0)) {
		return before
	}
	var extra, container protocol.ItemStack
	var w slotWear
	if change.wear > 0 {
		change.wear = c.pluginItemDamageHeld(hand, change.wear)
	}
	c.player.Inventory(func(inv *player.Inventory) {
		slot := rules.SlotOfHand(inv, hand)
		used = inv.Slots[slot]
		if change.wear > 0 {
			used, w = c.wearSlot(used, slot, rules.ProcessDurabilityChange(used, change.wear, c.ownDice()))
		}
		used.Count = max(0, used.Count-change.spent)
		stack := used
		if kind == finishMeal && stack.Empty() {
			stack = protocol.ItemStack{}
		}
		if change.container != nil {
			if before.Count == 1 {
				stack = *change.container
			} else {
				container = *change.container
			}
		}
		if applyComponents {
			count := used.Count
			if kind == useInAir {
				count = stack.Count
			}
			stack, extra = afterUseRemainder(before, count, stack)
		}
		if w.item != 0 || !stack.Equal(inv.Slots[slot]) || (change.consumed && !stack.Equal(before)) {
			w.payload, w.visible = c.setSlotUnder(inv, slot, stack)
		}
	})
	c.tellWear(w)
	if change.finishVibration && !used.Empty() {
		c.useVibration(used, rules.GameEventItemInteractFinish)
	}
	if kind == finishMeal && used.Empty() {
		c.spendUse()
	}
	if !container.Empty() {
		c.takeResult(container)
	}
	if !extra.Empty() {
		c.takeResult(extra)
	}
	if used.Empty() {
		return protocol.ItemStack{}
	}
	return used
}

func afterUseRemainder(before protocol.ItemStack, remaining int32, hand protocol.ItemStack) (protocol.ItemStack, protocol.ItemStack) {
	if remaining < before.Count {
		if remainder, ok := registry.StackUseRemainder(before); ok {
			if remaining == 0 {
				return remainder, protocol.ItemStack{}
			}
			return hand, remainder
		}
	}
	return hand, protocol.ItemStack{}
}

func (c *client) consumeHeld(hand int32) error {
	var payload []byte
	c.player.Inventory(func(inv *player.Inventory) {
		slot := rules.SlotOfHand(inv, hand)
		stack := inv.Slots[slot]
		if !stack.Empty() {
			stack.Count--
		}
		if stack.Empty() {
			stack = protocol.ItemStack{}
		}
		inv.Set(slot, stack)
		if c.itemUse == nil {
			payload = inv.WindowSlot(playerWindowID, int32(slot), stack)
		}
	})
	if c.itemUse != nil {
		c.itemUse.consumed = true
		return nil
	}
	if err := c.writePacket(protocol.IDPlayContainerSlot, "set container slot", payload); err != nil {
		return err
	}
	c.broadcastEquipment()
	return nil
}

func (c *client) deathDrops() []protocol.ItemStack {
	if c.player.GameMode() == protocol.GameModeSpectator {
		return nil
	}
	var drops []protocol.ItemStack
	c.player.Inventory(func(inv *player.Inventory) {
		keep := func(stack protocol.ItemStack) {
			if !stack.Empty() && !rules.PreventsEquipmentDrop(stack) {
				drops = append(drops, stack)
			}
		}
		for slot, stack := range inv.Slots {
			if slot >= player.ArmorSlot {
				keep(stack)
			}
		}
		keep(inv.Body)
		keep(inv.Saddle)
	})
	return drops
}

func (c *client) dropInventory(drops []protocol.ItemStack) [][]byte {
	if c.player.GameMode() == protocol.GameModeSpectator {
		return nil
	}
	var emptied [][]byte
	c.player.Inventory(func(inv *player.Inventory) {
		var grid [player.ArmorSlot]protocol.ItemStack
		copy(grid[:], inv.Slots[:])
		for slot, stack := range inv.Slots {
			if !stack.Empty() && slot >= player.ArmorSlot {
				emptied = append(emptied, inv.WindowSlot(playerWindowID, int32(slot), protocol.ItemStack{}))
			}
		}
		inv.Clear()
		copy(inv.Slots[:], grid[:])
	})
	pos := c.player.Position()
	dropY := pos.Y + c.dims(c.player.Appearance().Pose).EyeHeight - entity.ThrowSpawnBelow
	w := c.theWorld()
	its := make([]*itemEntity, 0, len(drops))
	for _, stack := range drops {
		vx, vy, vz := entity.DropVelocity(c.srv.popRng)
		its = append(its, c.srv.newItemEntity(w, stack, pos.X, dropY, pos.Z, vx, vy, vz, entity.ThrownPickupDelay))
	}
	c.srv.registerItems(w, its, true)
	c.srv.itemsSpawned(plugin.SpawnDefault, its...)
	return emptied
}

func spawnItemPayload(it *itemEntity) []byte {
	return spawnEntityPayload(spawnEntity{
		id: it.item.ID, uuid: it.uuid, typ: protocol.EntityTypeItem,
		x: it.item.X, y: it.item.Y - entity.ItemHalfSize, z: it.item.Z,
		vx: it.item.VX, vy: it.item.VY, vz: it.item.VZ,
	})
}

func itemMetadataPayload(it *itemEntity) []byte {
	return itemMetadataTable(it.item.ID, itemMetaSpawn, itemMetaOf(it), itemMeta{})
}

func itemFields(it *itemEntity) metaFields { return itemMetaOf(it).fields() }

type itemMeta struct {
	fire, noGravity bool
	frozen          int32
	custom          customName
	look            entityLook
	stack           *protocol.ItemStack
}

func itemMetaOf(it *itemEntity) itemMeta {
	return itemMeta{fire: it.item.FireFlag, noGravity: it.item.NoGravity, frozen: int32(it.item.TicksFrozen), custom: it.custom, look: it.look, stack: &it.item.Stack}
}

type itemMetaWalk uint8

const (
	itemMetaSpawn itemMetaWalk = iota
	itemMetaTick
)

func itemMetadataTable(id int32, walk itemMetaWalk, now, was itemMeta) []byte {
	var b protocol.Buffer
	b.PutVarInt(id)
	head := b.Len()
	if flags := now.look.flags(now.fire); flags != was.look.flags(was.fire) {
		b.PutMetadata(protocol.MetadataIndexEntityFlags, protocol.MetadataByte)
		b.PutU8(flags)
	}
	now.look.putSilent(&b, was.look.silent)
	now.custom.putMetadata(&b, was.custom)
	if now.noGravity != was.noGravity {
		b.PutMetadata(protocol.MetadataIndexNoGravity, protocol.MetadataBoolean)
		b.PutBool(now.noGravity)
	}
	if now.frozen != was.frozen {
		b.PutMetadata(protocol.MetadataIndexTicksFrozen, protocol.MetadataVarInt)
		b.PutVarInt(now.frozen)
	}
	if walk == itemMetaSpawn {
		b.PutMetadata(protocol.MetadataIndexItemSlot, protocol.MetadataSlot)
		b.PutSlot(*now.stack)
	}
	if b.Len() == head {
		return nil
	}
	b.EndMetadata()
	return b.Bytes()
}

func (m itemMeta) fields() metaFields {
	var f metaFields
	f.add(protocol.MetadataIndexEntityFlags, protocol.MetadataByte, func(b *protocol.Buffer) { b.PutU8(m.look.flags(m.fire)) })
	m.look.addSilentField(&f)
	m.custom.addFields(&f)
	f.add(protocol.MetadataIndexNoGravity, protocol.MetadataBoolean, func(b *protocol.Buffer) { b.PutBool(m.noGravity) })
	f.add(protocol.MetadataIndexTicksFrozen, protocol.MetadataVarInt, func(b *protocol.Buffer) { b.PutVarInt(m.frozen) })
	f.add(protocol.MetadataIndexItemSlot, protocol.MetadataSlot, func(b *protocol.Buffer) { b.PutSlot(*m.stack) })
	return f
}

func itemFireDelta(it *itemEntity) []byte {
	if it.item.FireFlag == it.sentFire && it.item.TicksFrozen == it.sentFrozen {
		return nil
	}
	now := itemMetaOf(it)
	was := now
	was.fire, was.frozen = it.sentFire, int32(it.sentFrozen)
	it.sentFire, it.sentFrozen = now.fire, it.item.TicksFrozen
	return itemMetadataTable(it.item.ID, itemMetaTick, now, was)
}

func (s *Server) sendItemMetadata(updates []itemMetadataUpdate) {
	for _, update := range updates {
		for _, id := range update.watchers {
			s.mu.RLock()
			c := s.clients[id]
			s.mu.RUnlock()
			if c == nil || c.theWorld() != update.it.w {
				continue
			}
			c.send(protocol.IDPlayEntityMetadata, update.metadata)
		}
	}
}

func pickupItemPayload(collected, collector, count int32) []byte {
	var b protocol.Buffer
	b.PutVarInt(collected)
	b.PutVarInt(collector)
	b.PutVarInt(count)
	return b.Bytes()
}

func removeEntitiesPayload(ids []int32) []byte {
	var b protocol.Buffer
	b.PutVarInt(int32(len(ids)))
	for _, id := range ids {
		b.PutVarInt(id)
	}
	return b.Bytes()
}

func (s *Server) burnSound(category int32, x, y, z float64) []byte {
	return soundEffectIDAt(registry.SoundEntityGenericBurn, category,
		x, y, z, 0.4, s.burnPitch())
}

func (s *Server) burnPitch() float32 { return 2.0 + s.soundRng.Float32()*0.4 }

func (s *Server) extinguishSound(category int32, x, y, z float64) []byte {
	return soundEffectIDAt(registry.SoundEntityGenericExtinguishFire, category,
		x, y, z, extinguishVolume, s.extinguishPitch())
}

const extinguishVolume = 0.7

func (s *Server) extinguishPitch() float32 {
	return 1.6 + (s.soundRng.Float32()-s.soundRng.Float32())*0.4
}

func candleExtinguishSound(x, y, z float64) []byte {
	return soundEffectIDAt(registry.SoundBlockCandleExtinguish, protocol.SoundCategoryBlock,
		x+0.5, y+0.5, z+0.5, 1.0, 1.0)
}

// Hold the item lock while saving a registered item.
func (s *Server) itemTwinAt(it *itemEntity, to *dimension, pos player.Position) *itemEntity {
	return tagTwin(itemOfTag(s, to.w, itemTag(it).Entries()), func(twin *itemEntity) { twin.item.SetPos(pos.X, pos.Y+entity.ItemHalfSize, pos.Z) })
}

func (s *Server) setItemsLocked(items []*itemEntity) {
	s.items = items
	s.itemCount.Store(int32(len(items)))
}

func (s *Server) appendItemLocked(it *itemEntity) {
	s.itemOrder++
	it.order = s.itemOrder
	it.sectionOrder = s.itemOrder
	s.items = append(s.items, it)
	s.itemCount.Store(int32(len(s.items)))
	itemTracker.file(s, it)
	if s.itemCols != nil {
		s.itemCols.add(it)
	}
}

func itemSectionOf(it *itemEntity) int64 {
	return world.SectionOf(it.item.FeetPosition())
}

func (s *Server) reorderIfSectionChanged(it *itemEntity, changed bool) {
	if changed {
		s.itemOrder++
		it.sectionOrder = s.itemOrder
	}
}

func dampensVibrations(stack protocol.ItemStack) bool {
	return registry.Item(stack.ItemID).InTag(registry.ItemTagIDDampensVibrations)
}
