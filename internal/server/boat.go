package server

import (
	"fmt"
	"log/slog"
	"maps"
	"math"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// Take boatsMu below s.mu and separately from other entity locks.

type boatEntity struct {
	boat *entity.Boat
	w    *world.World
	uuid uuid.UUID
	kind registry.EntityType
	// boatsMu guards the append order used by the tick.
	order uint64

	bodyTrack[boatShown]
	bodySeat

	firstX, firstY, firstZ float64

	portal rules.EntityPortal

	scoresSettled bool

	passengers []*boatPassenger

	cargo        []protocol.ItemStack
	cargoVersion uint64 // slot writes, guarded by boatsMu
	spawnReason  uint8  // plugin.SpawnReason+1; 0 means SpawnDefault

	lootTable string
	lootSeed  int64

	holder    int32
	leash     leashRef
	leashWait int

	tags nbt.StringSet

	custom customName
	look   entityLook

	carriedPassengers []nbt.Tag
}

func (it *boatEntity) tie(id int32, ref leashRef) {
	it.holder, it.leash, it.leashWait = id, ref, 0
}

func (it *boatEntity) untie() int32 {
	holder := it.holder
	it.holder, it.leash, it.leashWait = 0, leashRef{}, 0
	it.boat.LeashMomentum = 0
	return holder
}

type boatPassenger struct {
	c   *client
	ent *mobEntity
}

type boatShown struct {
	leftPaddle, rightPaddle bool
	hurtTime, hurtDir       int32
	hurtDamage              float64
	bubbleTime              int32

	flags  uint8
	silent bool
	frozen int32
}

func boatShownOf(it *boatEntity) boatShown {
	b := it.boat
	return boatShown{
		leftPaddle:  b.LeftPaddle,
		rightPaddle: b.RightPaddle,
		hurtTime:    b.HurtTime,
		hurtDir:     b.HurtDir,
		hurtDamage:  b.HurtDamage,
		bubbleTime:  int32(b.BubbleTime),
		flags:       it.look.flags(b.Burning),
		silent:      it.look.silent,
		frozen:      int32(b.TicksFrozen),
	}
}

var boatTracker = trackedKind[*boatEntity, boatShown]{
	admitsType:       func(typ string) bool { return entity.BoatKind(typ) != "" },
	invalidatePiston: func(dim *dimension) { dim.pistons.boats.built = false },
	pistonBit:        pistonBoats,

	rangeChunks: registry.EntityTypeOakBoat.Size().TrackingRange,
	passengerRange: func(it *boatEntity) int {
		r := 0
		for _, p := range it.passengers {
			if p.c != nil {
				r = max(r, registry.EntityTypePlayer.Size().TrackingRange)
			} else if p.ent != nil {
				r = max(r, mobStackRange(p.ent.mob))
			}
		}
		return r
	},
	interval: registry.EntityTypeOakBoat.Size().UpdateInterval,
	lock:     func(s *Server) *sync.Mutex { return &s.boatsMu },
	listed:   func(s *Server, it *boatEntity) { s.boatOrder++; it.order = s.boatOrder },
	list:     func(s *Server) *[]*boatEntity { return &s.boats },
	chunks:   func(s *Server) *entity.ChunkIndex[*boatEntity] { return &s.boatChunks },
	filing:   func(it *boatEntity) *entity.Filing { return &it.boat.Filing },
	uuid:     func(it *boatEntity) uuid.UUID { return it.uuid },
	track:    func(it *boatEntity) *bodyTrack[boatShown] { return &it.bodyTrack },
	world:    func(it *boatEntity) *world.World { return it.w },
	id:       func(it *boatEntity) int32 { return it.boat.ID },
	dead:     func(it *boatEntity) bool { return it.boat.Dead },
	crossed: func(_ *Server, it *boatEntity, at player.Position) {
		it.boat.VX, it.boat.VY, it.boat.VZ = 0, 0, 0
		it.boat.Yaw = at.Yaw
	},
	box: func(it *boatEntity) [6]float64 { return corners(it.boat.BlastBox()) },
	pose: func(it *boatEntity) bodyPose {
		b := it.boat
		return bodyPose{x: b.X, y: b.Y, z: b.Z, yaw: b.Yaw, onGround: b.OnGround}
	},
	portalDimensions: func(*boatEntity) (float64, float64) { return 2 * entity.BoatHalfWidth, entity.BoatHeight },
	portalCentered:   true,
	pairing:          boatPairing,
	seat:             (*boatEntity).riderSeat,
	own:              boatShownOf,
}

func (it *boatEntity) driver() *client {
	for _, p := range it.passengers {
		if p.c != nil {
			return p.c
		}
	}
	return nil
}

func (it *boatEntity) mobSeatOf(count, index int, m *entity.Mob) (float64, float64, float64) {
	return entity.BoatMobSeat(it.kind, count, index, m, it.boat.X, it.boat.Y, it.boat.Z, it.boat.Yaw)
}

func (it *boatEntity) playerSeatAt(count, index int, x, y, z float64, yaw float32) (float64, float64, float64) {
	return entity.BoatPlayerSeat(it.kind, count, index, x, y, z, yaw)
}

func (it *boatEntity) playerSeatOf(count, index int) (float64, float64, float64) {
	return it.playerSeatAt(count, index, it.boat.X, it.boat.Y, it.boat.Z, it.boat.Yaw)
}

func (it *boatEntity) playersAboard() []*client {
	var out []*client
	for _, p := range it.passengers {
		if p.c != nil {
			out = append(out, p.c)
		}
	}
	return out
}

func (it *boatEntity) passengerIDs() []int32 {
	return it.appendPassengerIDs(make([]int32, 0, len(it.passengers)))
}

func (it *boatEntity) appendPassengerIDs(ids []int32) []int32 {
	for _, p := range it.passengers {
		if p.c != nil {
			ids = append(ids, p.c.player.EntityID)
		} else {
			ids = append(ids, p.ent.mob.ID)
		}
	}
	return ids
}

type boatPad struct {
	w       *world.World
	x, y, z int32
}

// Write boat and mob state in separate lock phases, then send effects.
func (s *Server) tickBoats() {
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()

	for _, c := range clients {
		if !c.clientLoaded() {
			continue // still behind the loading screen; a later tick takes it
		}
		if saved := c.vehicleOnJoin.Load(); saved == nil || !c.savedVehicleChunkSent(*saved) {
			continue
		}
		// Hold saveMu across the move from the file's copy to the seat.
		c.saveMu.Lock()
		if saved := c.vehicleOnJoin.Swap(nil); saved != nil {
			s.remountSavedVehicle(c, c.dimension(), *saved)
		}
		c.saveMu.Unlock()
	}

	gate := s.newEntityGate()
	var held []*boatEntity
	defer func() { boatTracker.dormantPass(s, held) }()
	s.lockTick(&s.boatsMu)
	if len(s.boats) == 0 {
		s.unlockTick(&s.boatsMu)
		return
	}
	runs := s.tickRate.Running()
	var boatWorlds []*world.World
	var waitHulls []*boatEntity
	var leashWaits []leashWait
	for _, it := range s.boats {
		if it.boat.Dead {
			continue
		}
		if it.holder == 0 && it.leash.set() && (runs || it.driver() != nil) {
			waitHulls = append(waitHulls, it)
			leashWaits = append(leashWaits, leashWait{w: it.w, ref: it.leash})
		}
		if !slices.Contains(boatWorlds, it.w) {
			boatWorlds = append(boatWorlds, it.w)
		}
	}
	s.unlockTick(&s.boatsMu)
	if len(leashWaits) > 0 {
		s.restoreBoatLeashes(waitHulls, leashWaits)
	}

	tick, pct := s.trackingTick(), s.entityBroadcastRange.Load()
	watchers := make(map[*world.World][]trackingWatcher)
	for _, c := range clients {
		if c.player == nil {
			continue
		}
		watchers[c.theWorld()] = append(watchers[c.theWorld()], newTrackingWatcher(c, tick, pct))
	}
	near := nearbyWorlds(watchers, func(w trackingWatcher) trackingWatcher { return w })
	defer releaseNearbyWorlds(near)

	leashHolders := make(map[*world.World]map[int32]entity.LeashHolder, len(boatWorlds))
	for _, w := range boatWorlds {
		leashHolders[w] = s.boatLeashHolders(clients, w)
	}

	// Read mob state before taking the boat lock.
	teams := s.pushTeams()
	bodyIdx := s.boatBodies(clients, boatWorlds, teams, gate)

	fx := boatEffects{removals: make(map[*world.World][]int32)}
	var padBuf []entity.LilyPadCell
	var flakeBuf []int32

	var boarded []*mobEntity

	var unseat func(it *boatEntity)
	served := func(it *boatEntity) {
		boatTracker.unfile(it)
		fx.removals[it.w] = append(fx.removals[it.w], it.boat.ID)
		if !it.scoresSettled {
			s.entityDestroyed(it.uuid)
		}
		fx.breaks = append(fx.breaks, s.boatBreakOf(it))
		unseat(it)
	}
	unseat = func(it *boatEntity) {
		if len(it.passengers) > 0 {
			fx.news = append(fx.news, seatNews{w: it.w, vehicle: it.boat.ID, ids: nil})
		}
		for _, p := range it.passengers {
			ctx := rules.GameEventContext{}
			if p.c != nil {
				ctx = p.c.gameEventContext(0)
			} else {
				ctx.Mob = p.ent.uuid
			}
			fx.news[len(fx.news)-1].event(rules.GameEventEntityDismount, it.boat.X, it.boat.Y, it.boat.Z, ctx)
			if p.c != nil {
				pos := p.c.player.Position()
				var x, y, z float64
				if it.boat.Dead {
					d := p.c.dims(p.c.player.Appearance().Pose)
					x, y, z = entity.OffRemovedVehicle(it.w, pos.X, pos.Y, pos.Z, it.boat.Y, d.Width, d.Height)
				} else {
					x, y, z = rules.BoatDismountSpot(it.w, it.boat.X, it.boat.Y, it.boat.Z,
						pos.Yaw, rules.PlayerDismountPoses)
				}
				p.c.vehicle.Store(nil)
				fx.dismounts = append(fx.dismounts, boatPlayerSeat{c: p.c, x: x, y: y, z: z})
			} else {
				fx.offboards = append(fx.offboards, boatMobSeat{
					ent: p.ent, w: it.w, removed: it.boat.Dead,
					x: p.ent.mob.X, y: p.ent.mob.Y, z: p.ent.mob.Z,
					bx: it.boat.X, by: it.boat.Y, bz: it.boat.Z,
				})
			}
		}
		it.clearPassengers()
	}

	s.lockTick(&s.boatsMu)
	for w, wb := range bodyIdx {
		wb.fileHulls(w)
	}
	alive := s.boats[:0]
	for _, it := range s.boats {
		if it.boat.Dead {
			served(it)
			continue
		}
		if pos := (world.ChunkPos{X: world.ChunkOf(it.boat.X), Z: world.ChunkOf(it.boat.Z)}); !it.w.ChunkLoaded(pos) || !gate.ticks(it.w, it.boat.X, it.boat.Z) {
			held = append(held, it)
			alive = append(alive, it)
			continue
		}
		if (!runs || it.riding()) && it.driver() == nil {
			settleFrozenBoat(it, watchers[it.w], near[it.w], tick, &fx.out)
			alive = append(alive, it)
			continue
		}
		driver := it.driver()
		var bw entity.World = it.w
		if driver == nil {
			bw = boatBodyWorld(it.w, bodyIdx[it.w], it)
		}
		state := it.w.BlockAt(rules.BlockOf(it.boat.X), rules.BlockOf(it.boat.Y), rules.BlockOf(it.boat.Z))
		s.notePortalTouch(nil, it.uuid, it.w, it.boat.X, it.boat.Y, it.boat.Z, state)
		if kind, due := it.portal.Step(state, rules.PortalTransitionTime, vehiclePortalCooldownTicks); due && driver == nil {
			boatTracker.unfile(it)
			fx.travels = append(fx.travels, portalTravel[*boatEntity]{it: it, kind: kind})
			continue
		}
		sx, sy, sz := it.boat.X, it.boat.Y, it.boat.Z
		if driver != nil {
			// The driver moves the hull between ticks; sweep from this tick's baseline.
			sx, sy, sz = it.firstX, it.firstY, it.firstZ
		}
		from := entity.NewAABB(entity.BoatBoxAt(sx, sy, sz))
		var known player.Velocity
		if driver != nil {
			known = driver.player.KnownMovement()
		}
		if drop := stepBoat(it, bw, driver != nil, runs, known, leashHolders); drop != nil {
			fx.leashDrops = append(fx.leashDrops, *drop)
		}
		fx.movements.add(it.w, it.uuid, it.boat.Movement)
		if driver == nil {
			known = player.Velocity{X: it.boat.VX, Z: it.boat.VZ}
		}
		if it.boat.OnGround && !it.boat.Dead {
			if st, ok := groundStepOf(it.w, it.boat.X, it.boat.Y, it.boat.Z, entity.BoatHalfWidth, true); ok {
				fx.steps = append(fx.steps, st)
			}
		}
		if sp := it.boat.Splash; sp != nil {
			if driver != nil {
				sp.Ridden(known.X, known.Y, known.Z)
			}
			fx.splashes = append(fx.splashes, projectileSplash{w: it.w, x: sp.X, y: sp.Y, z: sp.Z, volume: sp.Volume, pitch: sp.Pitch})
		}
		if !it.look.silent {
			for _, ps := range it.boat.Paddles {
				fx.paddles = append(fx.paddles, boatPaddle{w: it.w, sound: ps})
			}
		}
		padBuf, flakeBuf = it.boat.InsideBlocks(it.w, sx, sy, sz, known.X, known.Z, padBuf, flakeBuf)
		for range it.boat.LavaHurts {
			fx.burns = append(fx.burns, burnSpot{it.w, it.boat.X, it.boat.Y, it.boat.Z})
		}
		fx.slides = appendSlides(fx.slides, honeySlide{it.w, it.boat.ID, it.boat.X, it.boat.Y, it.boat.Z}, it.boat.Slides)
		for range it.boat.Extinguishes {
			fx.fizzles = append(fx.fizzles, burnSpot{it.w, it.boat.X, it.boat.Y, it.boat.Z})
		}
		fx.addPutOut(it.w, it.boat)
		for _, c := range padBuf {
			fx.padCells = append(fx.padCells, boatPad{w: it.w, x: c.X, y: c.Y, z: c.Z})
		}
		for _, y := range flakeBuf {
			fx.flakes = append(fx.flakes, snowflakeSpot{it.w, it.boat.X, float64(y + 1), it.boat.Z})
		}
		if it.boat.EjectPassengers {
			it.boat.EjectPassengers = false
			unseat(it)
		}
		thrown := it.boat.Thrown
		it.boat.Thrown = entity.BoatThrowNone
		if it.boat.Dead {
			served(it)
			continue
		}
		if gx, gy, gz, ok := entity.EndGatewayInside(it.w, from, entity.NewAABB(it.boat.Box())); ok {
			fx.gateways = append(fx.gateways, gatewayTouch{
				w: it.w, x: gx, y: gy, z: gz, mu: &s.boatsMu,
				portal: &it.portal, cooldown: vehiclePortalCooldownTicks,
				move: func(to player.Position) { s.gatewayMoveBoat(it, to) },
			})
		}
		it.firstX, it.firstY, it.firstZ = it.boat.X, it.boat.Y, it.boat.Z

		for i, p := range it.passengers {
			if p.ent != nil {
				x, y, z := it.mobSeatOf(len(it.passengers), i, p.ent.mob)
				fx.carries = append(fx.carries, boatMobSeat{ent: p.ent, x: x, y: y, z: z, bx: it.boat.X, bz: it.boat.Z})
			}
		}
		capacity := entity.BoatCapacity(it.kind)
		playerFirst := len(it.passengers) > 0 && it.passengers[0].c != nil
		if !playerFirst && bodyIdx[it.w] != nil && len(bodyIdx[it.w].cands) > 0 && it.boat.CanTakePassenger(len(it.passengers), capacity) {
			took := 0
			wb := bodyIdx[it.w]
			pick := entity.NewAABB(it.boat.X-entity.BoatHalfWidth-0.2, it.boat.Y+0.01, it.boat.Z-entity.BoatHalfWidth-0.2,
				it.boat.X+entity.BoatHalfWidth+0.2, it.boat.Y+entity.BoatHeight-0.01, it.boat.Z+entity.BoatHalfWidth+0.2)
			wb.candGrid.Query(pick, func(i int32) {
				if len(it.passengers) >= capacity {
					return
				}
				cand := wb.cands[i]
				if slices.Contains(boarded, cand.ent) {
					return // this tick gave it another hull's seat
				}
				if !entity.BoatPushTouches(cand.x, cand.y, cand.z, cand.width, cand.height,
					it.boat.X, it.boat.Y, it.boat.Z) || !teams.pushable(it.uuid, cand.ent.uuid) {
					return
				}
				it.passengers = append(it.passengers, &boatPassenger{ent: cand.ent})
				hullRidersChanged()
				boarded = append(boarded, cand.ent)
				took++
				x, y, z := it.mobSeatOf(len(it.passengers), len(it.passengers)-1, cand.ent.mob)
				fx.boards = append(fx.boards, boatMobSeat{ent: cand.ent, boat: it, w: it.w, x: x, y: y, z: z, bx: it.boat.X, by: it.boat.Y, bz: it.boat.Z})
			})
			if took > 0 {
				fx.riders = append(fx.riders, it.playersAboard()...)
				fx.news = append(fx.news, seatNews{
					w: it.w, vehicle: it.boat.ID, ids: it.passengerIDs(),
				})
			}
		}
		fx.push(it, bodyIdx[it.w], teams)

		body := boatTracker.body(it)
		bounced := it.boat.TakeBounce()
		if bounced {
			fx.bounces = append(fx.bounces, bodyBounce{w: it.w, source: it.uuid, x: it.boat.X, y: it.boat.Y, z: it.boat.Z, halfWidth: entity.BoatHalfWidth})
		}
		mt := body.schedule(bounced)
		now := boatShownOf(it)
		still, prevTick := body.stillSince(tick)
		for _, i := range body.watchers(near[it.w]) {
			wh := watchers[it.w][i]
			c := wh.c
			if c.theWorld() != it.w {
				continue // crossed to another dimension since the snapshot
			}
			var was toldBody[boatShown]
			if p, ok := it.tracked.get(c); ok {
				was = *p
			}
			rec, seen := body.settleOrTold(wh, still, prevTick, &fx.out)
			if !seen {
				continue
			}
			switch thrown {
			case entity.BoatThrowSink:
				fx.metas.add(c, outbound{id: protocol.IDPlayEntityEvent, data: entityEventPayload(it.boat.ID, protocol.EntityStatusBoatSink)})
			case entity.BoatThrowLaunch:
				fx.metas.add(c, outbound{id: protocol.IDPlayEntityEvent, data: entityEventPayload(it.boat.ID, protocol.EntityStatusBoatLaunch)})
			}
			if was.own != now {
				fx.metas.add(c, outbound{id: protocol.IDPlayEntityMetadata, data: boatDeltaMetadata(it.boat.ID, was.own, now)})
				was.own = now
				*rec = was
			}
			if !mt.gate || c == driver && !mt.teleported {
				continue
			}
			tell := mt
			tell.resync = tell.resync || c == driver
			body.moveTold(rec, c, tell, &fx.out)
		}
		alive = append(alive, it)
	}
	s.boats = alive
	s.unlockTick(&s.boatsMu)

	fx.apply(s)
}

func (s *Server) boatLeashHolders(clients []*client, w *world.World) map[int32]entity.LeashHolder {
	holders := make(map[int32]entity.LeashHolder, len(clients))
	for _, c := range clients {
		if c.player == nil {
			continue
		}
		h := playerLeashHolder(c)
		h.SameLevel = c.theWorld() == w
		holders[c.player.EntityID] = h
	}
	s.knotsMu.Lock()
	for _, k := range s.knots {
		if k.w == w {
			h := knotHolderSnapshot(k)
			h.SameLevel = true
			holders[k.id] = h
		}
	}
	s.knotsMu.Unlock()
	var wanted []int32
	s.boatsMu.Lock()
	for _, it := range s.boats {
		if it.w == w && it.holder != 0 && it.holder != it.boat.ID {
			if _, ok := holders[it.holder]; !ok {
				wanted = append(wanted, it.holder)
			}
		}
	}
	if len(wanted) > 0 {
		for _, it := range s.boats {
			if it.w == w && slices.Contains(wanted, it.boat.ID) {
				holders[it.boat.ID] = boatLeashHolder(it)
			}
		}
		wanted = slices.DeleteFunc(wanted, func(id int32) bool { _, ok := holders[id]; return ok })
	}
	s.boatsMu.Unlock()
	if len(wanted) > 0 {
		s.minecartsMu.Lock()
		for _, it := range s.minecarts {
			if it.w == w && slices.Contains(wanted, it.cart.ID) {
				holders[it.cart.ID] = minecartLeashHolder(it)
			}
		}
		s.minecartsMu.Unlock()
		wanted = slices.DeleteFunc(wanted, func(id int32) bool { _, ok := holders[id]; return ok })
	}
	if len(wanted) > 0 {
		s.mobsMu.Lock()
		for _, id := range wanted {
			if ent := s.mobByEntityIDLocked(w, id); ent != nil {
				var movement *player.Velocity
				if rider, ok := holders[ent.mob.Horse.RiderID]; ok {
					movement = &rider.Movement
				}
				h := mobLeashHolder(ent.mob, movement)
				h.SameLevel = true
				holders[id] = h
			}
		}
		s.mobsMu.Unlock()
	}
	return holders
}

// The caller holds the boat lock.
func boatLeashHolder(it *boatEntity) entity.LeashHolder {
	b := it.boat
	movement := player.Velocity{X: b.VX, Y: b.VY, Z: b.VZ}
	if driver := it.driver(); driver != nil {
		movement = driver.player.KnownMovement()
	}
	return entity.LeashHolder{
		EntityID: b.ID, X: b.X, Y: b.Y, Z: b.Z,
		Width: 2 * entity.BoatHalfWidth, Height: entity.BoatHeight,
		Yaw: b.Yaw, Movement: movement,
		Present: !b.Dead, SameLevel: true,
	}
}

// The caller holds the minecart lock.
func minecartLeashHolder(it *minecartEntity) entity.LeashHolder {
	m := it.cart
	var movement player.Velocity
	if !math.IsNaN(m.VX) && !math.IsNaN(m.VY) && !math.IsNaN(m.VZ) {
		movement = player.Velocity{X: max(-0.4, min(m.VX, 0.4)), Y: m.VY, Z: max(-0.4, min(m.VZ, 0.4))}
	}
	return entity.LeashHolder{
		EntityID: m.ID, X: m.X, Y: m.Y, Z: m.Z,
		Width: 2 * entity.MinecartHalfWidth, Height: entity.MinecartHeight,
		Yaw: m.Yaw, Movement: movement,
		Present: !m.Dead, SameLevel: true,
	}
}

func (s *Server) leashLetGo(w *world.World, id, holder int32) {
	s.broadcastWorld(w, protocol.IDPlaySetEntityLink, leashLinkPayload(id, 0))
	if knot := knotTracker.byID(s, w, holder); knot != nil {
		s.discardEmptiedKnot(knot)
	}
}

func (s *Server) restoreBoatLeashes(hulls []*boatEntity, waits []leashWait) {
	knots := s.standLeashHolders(waits)
	var tied, dropped []leashTell
	s.boatsMu.Lock()
	for i, wt := range waits {
		it := hulls[i]
		if it.boat.Dead || it.holder != 0 || it.leash != wt.ref {
			continue // untied, re-tied or gone since the look
		}
		knots[i] = nil
		t := leashTell{w: it.w, id: it.boat.ID, holder: wt.holder, x: it.boat.X, y: it.boat.Y, z: it.boat.Z}
		if wt.holder != 0 {
			it.holder = wt.holder
			tied = append(tied, t)
			continue
		}
		if it.leashWait++; it.leashWait > entity.LeashRestoreTicks {
			it.untie()
			dropped = append(dropped, t)
		}
	}
	s.boatsMu.Unlock()
	s.tellLeashRestores(knots, tied, dropped)
}

func stepBoat(it *boatEntity, w entity.World, ridden, mobsRun bool, movement player.Velocity, holders map[*world.World]map[int32]entity.LeashHolder) *mobLeashDrop {
	if it.holder == 0 {
		it.boat.Step(w, ridden)
		return nil
	}
	holder := holders[it.w][it.holder]
	x, y, z := it.boat.X, it.boat.Y, it.boat.Z
	drop, broke := it.boat.StepLeashed(w, ridden, mobsRun && it.boat.ID > holder.EntityID, &holder, movement)
	if !drop {
		return nil
	}
	id := it.untie()
	md := &mobLeashDrop{w: it.w, mobID: it.boat.ID, holder: id,
		x: x, y: y, z: z}
	if broke {
		md.broke = true
		md.hx, md.hy, md.hz = holder.X, holder.Y, holder.Z
	}
	return md
}

// Read hulls before taking the other entity locks.
func (s *Server) hullsByWorld() map[*world.World][]entity.AABB {
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	hulls := make(map[*world.World][]entity.AABB, len(s.allDims()))
	for _, it := range s.boats {
		if it.boat.Dead {
			continue
		}
		hulls[it.w] = append(hulls[it.w], entity.NewAABB(it.boat.Box()))
	}
	return hulls
}

func (s *Server) nearHullsByWorld() map[*world.World][]entity.AABB {
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	if len(s.boats) == 0 {
		return nil
	}
	if s.hullMap == nil {
		s.hullMap = make(map[*world.World][]entity.AABB, len(s.allDims()))
	}
	for _, dim := range s.allDims() {
		dim.hulls = dim.hulls[:0]
		eachVehicleNear(dim, &dim.reach, s.boats, &s.boatChunks, func(it *boatEntity) (*world.World, float64, float64, bool) {
			return it.w, it.boat.X, it.boat.Z, it.boat.Dead
		}, func(it *boatEntity) {
			dim.hulls = append(dim.hulls, entity.NewAABB(it.boat.Box()))
		})
		s.hullMap[dim.w] = dim.hulls
	}
	return s.hullMap
}

func eachVehicleNear[T any](dim *dimension, reach *chunkReach, list []T, ix *entity.ChunkIndex[T],
	at func(T) (w *world.World, x, z float64, dead bool), yield func(T)) {
	if len(list) == 0 || len(reach.list) == 0 {
		return
	}
	if len(reach.list) > len(list) {
		for _, it := range list {
			if w, x, z, dead := at(it); w == dim.w && !dead {
				if _, ok := reach.set[entity.ChunkAt(x, z)]; ok {
					yield(it)
				}
			}
		}
		return
	}
	for _, pos := range reach.list {
		for it := range ix.In(pos) {
			if w, _, _, dead := at(it); w == dim.w && !dead {
				yield(it)
			}
		}
	}
}

func (s *Server) readMobReach() {
	s.boatsMu.Lock()
	hasVehicles := len(s.boats) != 0
	s.boatsMu.Unlock()
	if !hasVehicles {
		s.minecartsMu.Lock()
		hasVehicles = len(s.minecarts) != 0
		s.minecartsMu.Unlock()
	}
	dims := s.allDims()
	if !hasVehicles {
		// An arrival after seeding the inputs must never use last tick's reach.
		for _, dim := range dims {
			dim.reach.list = dim.reach.list[:0]
		}
		return
	}
	s.vehicleSpots = s.vehicleSpots[:0]
	s.boatsMu.Lock()
	s.vehicleSpots = vehicleChunks(s.vehicleSpots, &s.boatChunks, func(it *boatEntity) (*world.World, float64, float64) { return it.w, it.boat.X, it.boat.Z })
	s.boatsMu.Unlock()
	s.minecartsMu.Lock()
	s.vehicleSpots = vehicleChunks(s.vehicleSpots, &s.minecartChunks, func(it *minecartEntity) (*world.World, float64, float64) { return it.w, it.cart.X, it.cart.Z })
	s.minecartsMu.Unlock()
	s.reachGate = s.reuseEntityGate(s.reachGate)
	gate := s.reachGate
	s.lockTick(&s.mobsMu)
	defer s.unlockTick(&s.mobsMu)
	for _, dim := range dims {
		dim.reach.reset()
	}
	var dim *dimension
	for _, v := range s.vehicleSpots {
		if dim == nil || dim.w != v.w {
			dim = nil
			for _, d := range dims {
				if d.w == v.w {
					dim = d
					break
				}
			}
		}
		if dim != nil {
			addVehicleReach(dim, v.chunk, gate.worlds[dim.w], gate.reach)
		}
	}
}

type vehicleSpot struct {
	w     *world.World
	chunk world.ChunkPos
}

// Bodies of one chunk are visited together, so a repeat of the last world and chunk is skipped.
func vehicleChunks[T any](spots []vehicleSpot, ix *entity.ChunkIndex[T], at func(T) (*world.World, float64, float64)) []vehicleSpot {
	var last vehicleSpot
	for pos := range ix.Occupied() {
		for it := range ix.In(pos) {
			w, x, z := at(it)
			spot := vehicleSpot{w, entity.ChunkAt(x, z)}
			if spot != last {
				spots = append(spots, spot)
				last = spot
			}
		}
	}
	return spots
}

// A mob box is at most 16 blocks wide, so every mob reaching v is filed within 2 chunks of it.
func addVehicleReach(dim *dimension, v world.ChunkPos, gw gateWorld, reach int32) {
	if _, ok := dim.reach.searched[v]; ok {
		return
	}
	dim.reach.searched[v] = struct{}{}
	if !chunkRandomTicks(gw.centres, reach+2, v) && len(gw.forced) == 0 && !gw.ticketed {
		return
	}
	for cx := v.X - 2; cx <= v.X+2; cx++ {
		for cz := v.Z - 2; cz <= v.Z+2; cz++ {
			for m := range dim.mobs.chunks.In(world.ChunkPos{X: cx, Z: cz}) {
				minX, _, minZ, maxX, _, maxZ := m.BlastBox()
				if world.ChunkOf(minX)-1 <= v.X && v.X <= world.ChunkOf(maxX)+1 &&
					world.ChunkOf(minZ)-1 <= v.Z && v.Z <= world.ChunkOf(maxZ)+1 {
					dim.reach.set[v] = struct{}{}
					dim.reach.list = append(dim.reach.list, v)
					return
				}
			}
		}
	}
}

type chunkReach struct {
	set  map[world.ChunkPos]struct{}
	list []world.ChunkPos

	searched map[world.ChunkPos]struct{}

	lastBounds [4]int32
	lastValid  bool
}

func (r *chunkReach) reset() {
	clear(r.set)
	clear(r.searched)
	r.list = r.list[:0]
	r.lastValid = false
	if r.set == nil {
		r.set = make(map[world.ChunkPos]struct{})
		r.searched = make(map[world.ChunkPos]struct{})
	}
}

func (r *chunkReach) addBox(minX, _, minZ, maxX, _, maxZ float64) {
	x0, x1 := world.ChunkOf(minX)-1, world.ChunkOf(maxX)+1
	z0, z1 := world.ChunkOf(minZ)-1, world.ChunkOf(maxZ)+1
	bounds := [4]int32{x0, x1, z0, z1}
	if r.lastValid && r.lastBounds == bounds {
		return
	}
	r.lastBounds, r.lastValid = bounds, true
	for cx := x0; cx <= x1; cx++ {
		for cz := z0; cz <= z1; cz++ {
			pos := world.ChunkPos{X: cx, Z: cz}
			if _, ok := r.set[pos]; !ok {
				r.set[pos] = struct{}{}
				r.list = append(r.list, pos)
			}
		}
	}
}

type mobCandidate struct {
	ent           *mobEntity
	x, y, z       float64
	width, height float64
}

type boatWorldBodies struct {
	boxes   []entity.AABB
	grid    entity.BoxGrid
	mobs    []*mobEntity
	clients []*client

	pushers  []boatPusher
	cands    []mobCandidate
	candGrid entity.BoxGrid

	reach     []entity.AABB
	reachGrid entity.BoxGrid
	hulls     []*boatEntity
	hullGrid  entity.BoxGrid
	hullBox   []int32
	hullSlack float64
	mobIdx    map[*mobEntity]int32
	clientIdx map[*client]int32
	indexed   bool

	bodies  entity.Bodies
	skipBuf [4]int32
}

func (wb *boatWorldBodies) reset() {
	wb.boxes, wb.mobs, wb.clients, wb.pushers, wb.cands = wb.boxes[:0], wb.mobs[:0], wb.clients[:0], wb.pushers[:0], wb.cands[:0]
	wb.grid.Reset()
	wb.candGrid.Reset()
	wb.reach = wb.reach[:0]
	clear(wb.hulls)
	wb.hulls = wb.hulls[:0]
	wb.hullBox = wb.hullBox[:0]
	wb.reachGrid.Reset()
	wb.hullGrid.Reset()
	wb.hullSlack = 0
	wb.indexed = false
}

// The chunk reach bound is a deliberate departure from vanilla.
const boatReachMargin = 3.0

func (wb *boatWorldBodies) inReach(x, y, z, width, height float64) bool {
	half := width / 2
	box := entity.NewAABB(x-half, y, z-half, x+half, y+height, z+half)
	found := false
	wb.reachGrid.Query(box, func(i int32) {
		if !found && box.Crosses(wb.reach[i]) {
			found = true
		}
	})
	return found
}

func (wb *boatWorldBodies) add(box entity.AABB, m *mobEntity, c *client, p boatPusher) {
	wb.grid.Add(int32(len(wb.boxes)), box)
	wb.boxes = append(wb.boxes, box)
	wb.mobs = append(wb.mobs, m)
	wb.clients = append(wb.clients, c)
	wb.pushers = append(wb.pushers, p)
}

func (wb *boatWorldBodies) addSolid(box entity.AABB) int32 {
	i := int32(len(wb.boxes))
	wb.add(box, nil, nil, boatPusher{minY: math.Inf(1)})
	return i
}

func (wb *boatWorldBodies) index() {
	if wb.indexed {
		return
	}
	wb.indexed = true
	clear(wb.mobIdx)
	clear(wb.clientIdx)
	if wb.mobIdx == nil {
		wb.mobIdx = make(map[*mobEntity]int32)
		wb.clientIdx = make(map[*client]int32)
	}
	for i := range wb.boxes {
		if m := wb.mobs[i]; m != nil {
			wb.mobIdx[m] = int32(i)
		} else if wb.clients[i] != nil {
			wb.clientIdx[wb.clients[i]] = int32(i)
		}
	}
}

// Gather mob and player push inputs before taking the boat lock.
func (s *Server) boatBodies(clients []*client, worlds []*world.World, teams pushTeams, gate entityGate) map[*world.World]*boatWorldBodies {
	if s.boatScratch == nil {
		s.boatScratch = make(map[*world.World]*boatWorldBodies)
	}
	out := make(map[*world.World]*boatWorldBodies, len(worlds))
	for _, w := range worlds {
		wb := s.boatScratch[w]
		if wb == nil {
			wb = &boatWorldBodies{hullGrid: entity.BoxGrid{Cell: boatHullCell}}
			s.boatScratch[w] = wb
		}
		wb.reset()
		out[w] = wb
	}
	s.boatsMu.Lock()
	anyHull := false
	for _, it := range s.boats {
		if wb := out[it.w]; wb != nil && !it.boat.Dead && gate.ticksNear(it.w, it.boat.X, it.boat.Z) {
			anyHull = true
			b := it.boat
			speed := math.Max(math.Abs(b.VX), math.Max(math.Abs(b.VY), math.Abs(b.VZ)))
			m := boatReachMargin + speed
			box := entity.NewAABB(b.X-m, b.Y-m, b.Z-m, b.X+m, b.Y+entity.BoatHeight+m, b.Z+m)
			wb.reachGrid.Add(int32(len(wb.reach)), box)
			wb.reach = append(wb.reach, box)
			wb.hulls = append(wb.hulls, it)
			wb.hullBox = append(wb.hullBox, wb.addSolid(entity.NewAABB(entity.BoatBoxAt(b.X, b.Y, b.Z))))
		}
	}
	s.boatsMu.Unlock()
	if anyHull {
		s.minecartsMu.Lock()
		for _, c := range s.minecarts {
			if wb := out[c.w]; wb != nil && len(wb.hulls) > 0 && !c.cart.Dead {
				minX, minY, minZ, maxX, maxY, maxZ := c.cart.Box()
				if wb.inReach((minX+maxX)/2, minY, (minZ+maxZ)/2, maxX-minX, maxY-minY) {
					wb.addSolid(entity.NewAABB(minX, minY, minZ, maxX, maxY, maxZ))
				}
			}
		}
		s.minecartsMu.Unlock()
	}
	for _, c := range clients {
		if c.player == nil || c.player.GameMode() == protocol.GameModeSpectator ||
			c.player.Vitals().Dead {
			continue
		}
		wb := out[c.theWorld()]
		if wb == nil {
			continue
		}
		pos := c.player.Position()
		dims := c.dims(c.player.Appearance().Pose)
		half := dims.Width / 2
		team := teams.names[c.player.Name]
		wb.add(entity.NewAABB(pos.X-half, pos.Y, pos.Z-half,
			pos.X+half, pos.Y+dims.Height, pos.Z+half), nil, c,
			boatPusher{x: pos.X, minY: pos.Y, z: pos.Z, team: team, rule: teams.rules[team], pushes: s.tickRate.Running()})
	}
	s.mobsMu.Lock()
	for _, w := range worlds {
		wb := out[w]
		h := s.herdOf(w)
		h.mobsNearBoxes(wb.reach, func(m *entity.Mob) bool {
			if !wb.inReach(m.X, m.Y, m.Z, m.BbWidth(), m.BbHeight()) {
				return true
			}
			pushable := m.Pushable()
			boardable := !m.Dead && entity.BoatBoardable(m)
			if !pushable && !boardable {
				return true
			}
			ent := h.record(m)
			if ent == nil {
				return true
			}
			width, height := m.BbWidth(), m.BbHeight()
			half := width / 2
			if pushable {
				minX, minY, minZ, maxX, maxY, maxZ := m.BlastBox()
				wb.add(entity.NewAABB(minX, minY, minZ, maxX, maxY, maxZ), ent, nil, boatPusher{
					x: m.X, minY: minY, z: m.Z, team: m.Team, rule: m.TeamCollision,
					pushes: m.PushesCarts(), takes: !ent.seated() && len(m.Passengers) == 0,
				})
			}
			if !boardable || ent.vehicle != nil || ent.cart != nil {
				return true
			}
			wb.candGrid.Add(int32(len(wb.cands)), entity.NewAABB(m.X-half, m.Y, m.Z-half, m.X+half, m.Y+height, m.Z+half))
			wb.cands = append(wb.cands, mobCandidate{ent: ent, x: m.X, y: m.Y, z: m.Z, width: width, height: height})
			return true
		})
	}
	s.mobsMu.Unlock()
	return out
}

func boatBodyWorld(w *world.World, wb *boatWorldBodies, it *boatEntity) entity.World {
	if wb == nil || len(wb.boxes) == 0 {
		return w
	}
	skip := wb.skipBuf[:0]
	if len(it.passengers) > 0 {
		wb.index()
	}
	for i, h := range wb.hulls {
		if h == it {
			skip = append(skip, wb.hullBox[i])
			break
		}
	}
	for _, p := range it.passengers {
		if i, ok := wb.mobIdx[p.ent]; p.ent != nil && ok {
			skip = append(skip, i)
		}
		if i, ok := wb.clientIdx[p.c]; p.c != nil && ok {
			skip = append(skip, i)
		}
	}
	wb.bodies = entity.Bodies{World: w, Boxes: wb.boxes, Grid: &wb.grid, Skip: skip}
	return &wb.bodies
}

type boatBreak struct {
	w        *world.World
	id       int32
	name     string
	x, y, z  float64
	withItem bool
	itemName *protocol.Text
	cargo    []protocol.ItemStack

	leashHolder int32

	died bool
}

// Read under the boat lock and drop the stacks after releasing it.
func (s *Server) boatBreakOf(it *boatEntity) boatBreak {
	b := boatBreak{
		w:           it.w,
		id:          it.boat.ID,
		name:        it.kind.Name(),
		x:           it.boat.X,
		y:           it.boat.Y,
		z:           it.boat.Z,
		withItem:    !it.boat.NoLoot,
		itemName:    customNameText(it.custom.tag()),
		leashHolder: it.untie(),
		died:        !it.scoresSettled,
	}
	s.unpackBoatLoot(it, lootOpener{})
	b.cargo = it.cargo
	it.cargo = nil
	return b
}

func (s *Server) unpackBoatLoot(it *boatEntity, opener lootOpener) string {
	table := it.lootTable
	if table == "" || it.cargo == nil {
		return ""
	}
	// Keep unknown loot tables pending through saves. Vanilla clears them on unpack.
	if !s.fillContainerLootAt(it.w, it.boat.X, it.boat.Y, it.boat.Z, table, it.lootSeed, it.cargo, opener) {
		return ""
	}
	it.cargoVersion++
	it.lootTable, it.lootSeed = "", 0
	return table
}

func (s *Server) syncBoatViewers(it *boatEntity) {
	s.syncVehicleViewers(vehicleViewerKey{boat: it}, func() []protocol.ItemStack {
		s.boatsMu.Lock()
		defer s.boatsMu.Unlock()
		return slices.Clone(it.cargo)
	})
}

type lootOpener struct {
	this rules.LootEntity
	luck float32
}

// Resolve the opener before the container lock, which ranks below inventory.
func (c *client) lootOpener() lootOpener {
	this := c.LootEntity()
	tag := c.lootNBTRiding()()
	this.NBT = func() nbt.Compound { return tag }
	this.Freeze()
	return lootOpener{this: this, luck: float32(c.luckAttribute())}
}

func (s *Server) fillContainerLoot(w *world.World, x, y, z int32, table string, seed int64, slots []protocol.ItemStack, opener lootOpener) bool {
	return s.fillContainerLootAt(w, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, table, seed, slots, opener)
}

func (s *Server) fillContainerLootAt(w *world.World, x, y, z float64, table string, seed int64, slots []protocol.ItemStack, opener lootOpener) bool {
	bx, by, bz := rules.BlockOf(x), rules.BlockOf(y), rules.BlockOf(z)
	ctx := s.mapLootContext(w, bx, by, bz)
	ctx.Level = s.lootLevelAt(w, x, y, z)
	ctx.Origin, ctx.HasOrigin = [3]float64{x, y, z}, true
	ctx.BlockAt = func(dx, dy, dz int32) uint16 { return w.BlockAt(bx+dx, by+dy, bz+dz) }
	ctx.BiomeAt = func(dx, dy, dz int32) string { return w.BiomeAt(bx+dx, by+dy, bz+dz) }
	ctx.This, ctx.Luck = opener.this, opener.luck
	ctx.Random = rules.SeededLootRandom(seed)
	return rules.FillLootReviewed(table, ctx, s.levelRng, slots, s.lootReview(w, table, bx, by, bz))
}

func (s *Server) lootFillFor(opener lootOpener) world.LootFill {
	return func(w *world.World, x, y, z int32, table string, seed int64, slots []protocol.ItemStack) bool {
		return s.fillContainerLoot(w, x, y, z, table, seed, slots, opener)
	}
}

func (s *Server) rollLoot(w *world.World, x, y, z int32, table string, seed int64, opener lootOpener, tool protocol.ItemStack) ([]protocol.ItemStack, bool) {
	return s.rollLootWith(&rules.LootContext{Level: s.lootLevelAtBlock(w, x, y, z), Tool: rules.ToolOf(tool), This: opener.this, Luck: opener.luck}, table, seed)
}

func (s *Server) rollLootWith(ctx *rules.LootContext, table string, seed int64) ([]protocol.ItemStack, bool) {
	data, known := registry.FindLootTable(table)
	if !known {
		return nil, false
	}
	if seed != 0 {
		ctx.Random = rules.SeededLootRandom(seed)
	}
	return rules.RollLootTable(table, data, ctx, s.levelRng), true
}

func (s *Server) breakBoat(br boatBreak) {
	s.spillContainer(br.w, int32(math.Floor(br.x)), int32(math.Floor(br.y)), int32(math.Floor(br.z)), br.cargo)
	if br.leashHolder != 0 {
		s.dropLeadItem(br.w, br.x, br.y, br.z)
		s.broadcastWorld(br.w, protocol.IDPlaySetEntityLink, leashLinkPayload(br.id, 0))
		if knot := knotTracker.byID(s, br.w, br.leashHolder); knot != nil {
			s.discardEmptiedKnot(knot)
		}
	}
	if br.withItem && br.w.BoolRule(world.RuleEntityDrops) {
		if id, ok := registry.ItemID(br.name); ok {
			s.spawnItemAtFeet(br.w, protocol.ItemStack{ItemID: id, Count: 1, CustomName: br.itemName}, br.x, br.y, br.z)
		}
	}
}

func (s *Server) spawnBoat(w *world.World, name string, x, y, z float64, yaw float32, custom customName) *boatEntity {
	if _, ok := registry.EntityTypeID(name); !ok {
		slog.Error("the entity registry has no boat for the item", "item", name)
		return nil
	}
	it := s.newBoat(w, name, x, y, z, yaw)
	it.custom = custom
	s.registerBoat(it)
	s.bodySpawned(it.uuid, plugin.SpawnDefault)
	return it
}

func (s *Server) newBoatFromItem(w *world.World, name string, x, y, z float64, yaw float32, stack protocol.ItemStack) *boatEntity {
	it := s.newBoat(w, name, x, y, z, yaw)
	if tag := itemEntityTag(boatTag(it).Entries(), stack, it.entityTypeID()); tag != nil {
		applyBoatTag(it, tag)
	}
	it.boat.Yaw = yaw
	return it
}

func (s *Server) newBoat(w *world.World, name string, x, y, z float64, yaw float32) *boatEntity {
	typ, _ := registry.EntityTypeByName(name)
	it := &boatEntity{
		boat: entity.NewBoat(s.nextEntity(), x, y, z, yaw),
		uuid: uuid.New(),
		w:    w,
		kind: typ,
	}
	it.firstX, it.firstY, it.firstZ = x, y, z
	if entity.IsChestBoat(it.kind) {
		it.cargo = make([]protocol.ItemStack, entity.BoatCargoSlots)
	}
	return it
}

func (s *Server) summonBoat(w *world.World, reason plugin.SpawnReason, name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	kind := entity.BoatKind(name)
	compound := summonTag(tag, kind, x, y, z)
	it, err := summonLoaded(s, w, x, z, compound, boatOfTag, func(it *boatEntity) uuid.UUID { return it.uuid })
	if err != nil {
		return 0, uuid.Nil, err
	}
	it.boat.SetPos(x, y, z)
	it.spawnReason = spawnReasonCode(reason)
	if err := s.registerSummonedVehicle(w, compound, vehicleSeat{boat: it}, reason); err != nil {
		return 0, uuid.Nil, err
	}
	return it.boat.ID, it.uuid, nil
}

func (s *Server) registerBoat(it *boatEntity) {
	boatTracker.register(s, it)
	s.boatsMu.Lock()
	s.minecartsMu.Lock()
	if s.cartCols != nil {
		s.cartCols.addBoat(it)
		if len(s.cartCols.boats) > 0 {
			s.cartColsEmptyWorld.Store(nil)
		}
	}
	s.minecartsMu.Unlock()
	s.boatsMu.Unlock()
}

func boatPairing(it *boatEntity) []outbound {
	packets := boatPairingPackets(it)
	if len(it.passengers) > 0 {
		packets = append(packets, boatPassengersPacket(it))
	}
	return bundle(it.mountPairing(packets))
}

func boatJoinPairing(it *boatEntity) []outbound {
	packets := bundle(boatPairingPackets(it))
	if len(it.passengers) > 0 {
		packets = append(packets, boatPassengersPacket(it))
	}
	return it.mountPairing(packets)
}

func boatPairingPackets(it *boatEntity) []outbound {
	packets := pairing(outbound{id: protocol.IDPlaySpawnEntity, data: boatSpawnPayload(it)}, outbound{id: protocol.IDPlayEntityMetadata, data: boatSpawnMetadataPayload(it)})
	if it.holder != 0 {
		packets = append(packets, outbound{id: protocol.IDPlaySetEntityLink,
			data: leashLinkPayload(it.boat.ID, it.holder)})
	}
	return packets
}

func boatPassengersPacket(it *boatEntity) outbound {
	return outbound{id: protocol.IDPlaySetPassengers, data: setPassengersPayload(it.boat.ID, it.passengerIDs())}
}

func boatSpawnPayload(it *boatEntity) []byte {
	b := it.boat
	return spawnEntityPayload(spawnEntity{
		id: b.ID, uuid: it.uuid, typ: it.entityTypeID(),
		x: b.X, y: b.Y, z: b.Z,
		vx: b.VX, vy: b.VY, vz: b.VZ,
		yaw: encodeAngle(b.Yaw),
	})
}

func (it *boatEntity) entityType() string { return it.kind.Name() }

func (it *boatEntity) entityTypeID() int32 { return int32(it.kind) }

func boatSpawnMetadataPayload(it *boatEntity) []byte {
	b := it.boat
	if b.HurtTime == 0 && b.HurtDir == protocol.BoatHurtDirDefault && b.HurtDamage == 0 &&
		!b.LeftPaddle && !b.RightPaddle && !b.NoGravity && b.BubbleTime == 0 && b.TicksFrozen == 0 && !b.Burning &&
		it.custom == (customName{}) && it.look.flags(false) == 0 && !it.look.silent {
		return nil
	}
	return boatMetadataFields(b, it.look.flags(b.Burning), it.look.flags(b.Burning) != 0, it.custom, it.look.silent, false, b.NoGravity, b.HurtTime != 0, b.HurtDir != protocol.BoatHurtDirDefault,
		b.HurtDamage != 0, b.LeftPaddle, b.RightPaddle, b.BubbleTime != 0, b.TicksFrozen != 0)
}

func boatFields(it *boatEntity) metaFields {
	var m metaFields
	m.add(protocol.MetadataIndexEntityFlags, protocol.MetadataByte, func(b *protocol.Buffer) { b.PutU8(it.look.flags(it.boat.Burning)) })
	m.add(protocol.MetadataIndexNoGravity, protocol.MetadataBoolean, func(b *protocol.Buffer) { b.PutBool(it.boat.NoGravity) })
	m.add(protocol.MetadataIndexTicksFrozen, protocol.MetadataVarInt, func(b *protocol.Buffer) { b.PutVarInt(int32(it.boat.TicksFrozen)) })
	it.look.addSilentField(&m)
	it.custom.addFields(&m)
	return m
}

func boatDeltaMetadata(id int32, was, now boatShown) []byte {
	if was == now {
		return nil
	}
	return boatMetadataFields(&entity.Boat{
		ID:         id,
		HurtTime:   now.hurtTime,
		HurtDir:    now.hurtDir,
		HurtDamage: now.hurtDamage,
		LeftPaddle: now.leftPaddle, RightPaddle: now.rightPaddle,
		BubbleTime: int(now.bubbleTime), TicksFrozen: int(now.frozen),
	}, now.flags, was.flags != now.flags, customName{}, now.silent, was.silent, false, was.hurtTime != now.hurtTime, was.hurtDir != now.hurtDir,
		was.hurtDamage != now.hurtDamage, was.leftPaddle != now.leftPaddle,
		was.rightPaddle != now.rightPaddle, was.bubbleTime != now.bubbleTime, was.frozen != now.frozen)
}

func boatMetadataFields(b *entity.Boat, flags uint8, tellFlags bool, custom customName, silent, wasSilent, noGravity, time, dir, damage, left, right, splash, frozen bool) []byte {
	var buf protocol.Buffer
	buf.PutVarInt(b.ID)
	if tellFlags {
		buf.PutMetadata(protocol.MetadataIndexEntityFlags, protocol.MetadataByte)
		buf.PutU8(flags)
	}
	entityLook{silent: silent}.putSilent(&buf, wasSilent)
	custom.putMetadata(&buf, customName{})
	if noGravity {
		buf.PutMetadata(protocol.MetadataIndexNoGravity, protocol.MetadataBoolean)
		buf.PutBool(true)
	}
	if frozen {
		buf.PutMetadata(protocol.MetadataIndexTicksFrozen, protocol.MetadataVarInt)
		buf.PutVarInt(int32(b.TicksFrozen))
	}
	if time {
		buf.PutMetadata(protocol.MetadataIndexVehicleShake, protocol.MetadataVarInt)
		buf.PutVarInt(b.HurtTime)
	}
	if dir {
		buf.PutMetadata(protocol.MetadataIndexVehicleShakeDirection, protocol.MetadataVarInt)
		buf.PutVarInt(b.HurtDir)
	}
	if damage {
		buf.PutMetadata(protocol.MetadataIndexVehicleShakeDamage, protocol.MetadataFloat)
		buf.PutF32(float32(b.HurtDamage))
	}
	if left {
		buf.PutMetadata(protocol.MetadataIndexBoatLeftPaddle, protocol.MetadataBoolean)
		buf.PutBool(b.LeftPaddle)
	}
	if right {
		buf.PutMetadata(protocol.MetadataIndexBoatRightPaddle, protocol.MetadataBoolean)
		buf.PutBool(b.RightPaddle)
	}
	if splash {
		buf.PutMetadata(protocol.MetadataIndexBoatBubbleTime, protocol.MetadataVarInt)
		buf.PutVarInt(int32(b.BubbleTime))
	}
	buf.EndMetadata()
	return buf.Bytes()
}

func setPassengersPayload(vehicle int32, passengers []int32) []byte {
	var buf protocol.Buffer
	buf.PutVarInt(vehicle)
	buf.PutVarInt(int32(len(passengers)))
	for _, p := range passengers {
		buf.PutVarInt(p)
	}
	return buf.Bytes()
}

func (c *client) handleUseBoat(hand int32) bool {
	if c.player.Vitals().Dead {
		return false
	}
	mode := c.player.GameMode()
	if mode == protocol.GameModeSpectator {
		return false
	}
	held := c.heldItem(hand)
	name, boat := entity.HeldBoat(held)
	if !boat {
		return false
	}
	pos := c.player.Position()
	eyeY := pos.Y + c.dims(c.player.Appearance().Pose).EyeHeight
	w := c.theWorld()
	if c.srv.eyeInsidePickable(c, w, pos.X, eyeY, pos.Z) {
		return false
	}
	reach := c.blockRange()
	dx, dy, dz := entity.LookVector(pos.Yaw, pos.Pitch)
	x, y, z, ok := rules.BoatSpot(w, pos.X, eyeY, pos.Z, dx, dy, dz, reach)
	if !ok {
		return false
	}
	it := c.srv.newBoatFromItem(w, name, x, y, z, pos.Yaw, held)
	b := it.boat
	if !rules.BoatFits(w, b.X, b.Y, b.Z) || c.srv.boatCrossesBody(w, b.X, b.Y, b.Z) {
		return false
	}
	if mode != protocol.GameModeCreative {
		if err := c.consumeHeld(hand); err != nil {
			return false
		}
	}
	c.srv.registerBoat(it)
	c.srv.bodySpawned(it.uuid, plugin.SpawnDefault)
	c.gameEventAt(rules.GameEventEntityPlace, x, y, z, 0)
	c.awardItemStat(registry.StatTypeUsed, held.ItemID, 1)
	slog.Debug("boat laid", "kind", name, "x", x, "y", y, "z", z, "by", c.player.Name)
	return true
}

func (s *Server) eyeInsidePickable(layer *client, w *world.World, x, y, z float64) bool {
	inside := func(minX, minY, minZ, maxX, maxY, maxZ float64) bool {
		return x >= minX && x <= maxX && y >= minY && y <= maxY && z >= minZ && z <= maxZ
	}

	s.mu.RLock()
	for _, other := range s.clients {
		if other == layer || other.player == nil || other.theWorld() != w ||
			other.player.GameMode() == protocol.GameModeSpectator {
			continue
		}
		pos := other.player.Position()
		dims := other.dims(other.player.Appearance().Pose)
		half := dims.Width / 2
		if inside(pos.X-half, pos.Y, pos.Z-half, pos.X+half, pos.Y+dims.Height, pos.Z+half) {
			s.mu.RUnlock()
			return true
		}
	}
	s.mu.RUnlock()

	s.itemsMu.Lock()
	for _, it := range s.items {
		if !it.item.Dead && it.w == w && inside(it.item.BlastBox()) {
			s.itemsMu.Unlock()
			return true
		}
	}
	s.itemsMu.Unlock()

	s.arrowsMu.Lock()
	for _, it := range s.arrows {
		if !it.arrow.Dead && it.w == w && inside(it.arrow.BlastBox()) {
			s.arrowsMu.Unlock()
			return true
		}
	}
	s.arrowsMu.Unlock()

	s.arrowsMu.Lock()
	for _, it := range s.thrown {
		if !it.throwable.Dead && it.w == w && inside(it.throwable.BlastBox()) {
			s.arrowsMu.Unlock()
			return true
		}
	}
	s.arrowsMu.Unlock()

	s.orbsMu.Lock()
	for _, it := range s.orbs {
		if !it.orb.Dead && it.w == w && inside(it.orb.BlastBox()) {
			s.orbsMu.Unlock()
			return true
		}
	}
	s.orbsMu.Unlock()

	s.tntMu.Lock()
	for _, it := range s.tnts {
		if !it.tnt.Dead && it.w == w && inside(it.tnt.BlastBox()) {
			s.tntMu.Unlock()
			return true
		}
	}
	s.tntMu.Unlock()

	s.fallingMu.Lock()
	for _, it := range s.fallings {
		if !it.fb.Dead && it.w == w && inside(it.fb.BlastBox()) {
			s.fallingMu.Unlock()
			return true
		}
	}
	s.fallingMu.Unlock()

	s.boatsMu.Lock()
	for _, it := range s.boats {
		if !it.boat.Dead && it.w == w && inside(it.boat.BlastBox()) {
			s.boatsMu.Unlock()
			return true
		}
	}
	s.boatsMu.Unlock()

	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(w).book {
		if !m.Dead && inside(m.BlastBox()) {
			return true
		}
	}
	return false
}

func (s *Server) boatCrossesBody(w *world.World, x, y, z float64) bool {
	crosses := func(bMinX, bMinY, bMinZ, bMaxX, bMaxY, bMaxZ float64) bool {
		return entity.BoatSpotCrosses(x, y, z, bMinX, bMinY, bMinZ, bMaxX, bMaxY, bMaxZ)
	}

	s.mu.RLock()
	for _, other := range s.clients {
		if other.player == nil || other.theWorld() != w ||
			other.player.GameMode() == protocol.GameModeSpectator || other.player.Vitals().Dead {
			continue
		}
		pos := other.player.Position()
		if !other.flying.Load() && other.climbableAt(pos) {
			continue
		}
		dims := other.dims(other.player.Appearance().Pose)
		half := dims.Width / 2
		if crosses(pos.X-half, pos.Y, pos.Z-half, pos.X+half, pos.Y+dims.Height, pos.Z+half) {
			s.mu.RUnlock()
			return true
		}
	}
	s.mu.RUnlock()

	s.boatsMu.Lock()
	for _, it := range s.boats {
		if !it.boat.Dead && it.w == w && crosses(it.boat.Box()) {
			s.boatsMu.Unlock()
			return true
		}
	}
	s.boatsMu.Unlock()

	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(w).book {
		if m.BlocksBoatSpot(w) && crosses(m.BlastBox()) {
			return true
		}
	}
	return false
}

func (c *client) ridingBoat() bool {
	return c.vehicle.Load() != nil
}

func (c *client) handleMoveVehicle(r *protocol.Reader) error {
	x, y, z := r.ReadF64(), r.ReadF64(), r.ReadF64()
	yaw, pitch := r.ReadF32(), r.ReadF32()
	onGround := r.ReadBool()
	if err := r.Err(); err != nil {
		return c.decodeFailure("move_vehicle", err)
	}
	if containsInvalidValues(x, y, z, yaw, pitch) {
		return c.disconnect(fmt.Errorf("invalid vehicle movement from %s", c.player.Name),
			protocol.Text{Translate: "multiplayer.disconnect.invalid_vehicle_movement"})
	}
	if !c.clientLoaded() {
		return nil
	}
	it := c.vehicle.Load()
	if it == nil {
		if ent := c.mount.Load(); ent != nil && ent.w == c.theWorld() {
			c.srv.moveHorse(c, ent, clampHorizontal(x), clampVertical(y), clampHorizontal(z),
				command.WrapDegrees(yaw), pitch, onGround)
		}
		return nil
	}
	if it.w != c.theWorld() {
		return nil // a stale drive: the seat was given up already
	}
	c.srv.moveBoat(c, it, clampHorizontal(x), clampVertical(y), clampHorizontal(z),
		command.WrapDegrees(yaw), onGround)
	return nil
}

func (c *client) handlePaddleBoat(r *protocol.Reader) error {
	left, right := r.ReadBool(), r.ReadBool()
	if err := r.Err(); err != nil {
		return c.decodeFailure("paddle_boat", err)
	}
	if !c.clientLoaded() {
		return nil
	}
	it := c.vehicle.Load()
	if it == nil {
		return nil
	}
	s := c.srv
	s.boatsMu.Lock()
	if it.driver() == c {
		it.boat.LeftPaddle, it.boat.RightPaddle = left, right
	}
	s.boatsMu.Unlock()
	return nil
}

// Take the boat and mob locks separately.
func (s *Server) mobLeftItsBoat(ent *mobEntity) {
	s.removeMobFromBoat(ent, true)
}

func (s *Server) removeMobFromBoat(ent *mobEntity, reposition bool) {
	var (
		w          *world.World
		id         int32
		ids        []int32
		bx, by, bz float64
		found      bool
	)
	s.boatsMu.Lock()
	for _, it := range s.boats {
		for i, p := range it.passengers {
			if p.ent != ent {
				continue
			}
			it.passengers = slices.Delete(it.passengers, i, i+1)
			hullRidersChanged()
			w, id, ids = it.w, it.boat.ID, it.passengerIDs()
			bx, by, bz = it.boat.X, it.boat.Y, it.boat.Z
			found = true
			break
		}
		if found {
			break
		}
	}
	s.boatsMu.Unlock()
	s.mobsMu.Lock()
	if found || ent.vehicle != nil {
		ent.vehicle = nil
		ent.mob.RidesVehicle = false
		ent.mob.BoardingCooldown = boardingCooldown
	}
	if found && reposition {
		m := ent.mob
		x, y, z := rules.BoatDismountSpot(w, bx, by, bz, m.Yaw,
			[]rules.DismountPose{{Dims: rules.PlayerDimensions{Width: m.BbWidth(), Height: m.BbHeight()}}})
		m.SetPos(x, y, z)
	}
	s.mobsMu.Unlock()
	if !found {
		return
	}
	s.gameEvent(w, rules.GameEventEntityDismount, bx, by, bz, rules.GameEventContext{Mob: ent.uuid})
	s.broadcastWorld(w, protocol.IDPlaySetPassengers, setPassengersPayload(id, ids))
}

// Seat the mob before showing it so its first tick sees the vehicle.
func (s *Server) mobTookOverBoat(old, next *mobEntity) (*boatEntity, []int32) {
	var (
		it         *boatEntity
		ids        []int32
		bx, by, bz float64
	)
	s.boatsMu.Lock()
	for _, cand := range s.boats {
		for i, p := range cand.passengers {
			if p.ent != old {
				continue
			}
			cand.passengers = append(cand.passengers[:i], cand.passengers[i+1:]...)
			cand.passengers = append(cand.passengers, &boatPassenger{ent: next})
			hullRidersChanged()
			it, ids = cand, cand.passengerIDs()
			bx, by, bz = cand.boat.X, cand.boat.Y, cand.boat.Z
			break
		}
		if it != nil {
			break
		}
	}
	s.boatsMu.Unlock()
	if it == nil {
		return nil, nil
	}
	s.mobsMu.Lock()
	next.vehicle = it
	next.mob.Carrier = it.uuid
	next.mob.StartRiding()
	s.mobsMu.Unlock()
	s.gameEvent(it.w, rules.GameEventEntityDismount, bx, by, bz, rules.GameEventContext{Mob: old.uuid})
	return it, ids
}

func (c *client) useOnBoat(it *boatEntity, hand int32, sneaking bool) error {
	pos := c.player.Position()
	c.srv.boatsMu.Lock()
	minX, minY, minZ, maxX, maxY, maxZ := it.boat.Box()
	c.srv.boatsMu.Unlock()
	if !rules.WithinEntityInteractionRange(c.entityRange(),
		pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z,
		minX, minY, minZ, maxX, maxY, maxZ) {
		return nil
	}
	if c.player.GameMode() == protocol.GameModeSpectator {
		if !entity.IsChestBoat(it.kind) {
			return nil
		}
		c.srv.boatsMu.Lock()
		unrolled := it.lootTable != ""
		c.srv.boatsMu.Unlock()
		if unrolled {
			return nil
		}
		return c.openBoatCargo(it)
	}
	if sneaking && c.tieLedOntoBoat(it) {
		return nil
	}
	if handled, err := c.leashBoat(it, hand); handled {
		return err
	}
	if !sneaking && c.srv.boatHasFreeSeat(it) {
		c.useSwing = swingPredicted
		c.srv.mountBoat(c, it, false)
		return nil
	}
	if entity.IsChestBoat(it.kind) {
		c.useSwing = swingPredicted
		return c.openBoatCargo(it)
	}
	return nil // a sneaking hand, or a full plain boat, mounts nothing
}

func (s *Server) boatHasFreeSeat(it *boatEntity) bool {
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	return it.boat.CanTakePassenger(len(it.passengers), entity.BoatCapacity(it.kind))
}

func (c *client) leashBoat(it *boatEntity, hand int32) (handled bool, err error) {
	s := c.srv
	held := c.heldItem(hand)
	item := registry.Item(held.ItemID)
	// Read player IDs before taking the boat lock.
	playerIDs := s.playerEntityIDs()

	if item == registry.ItemShears {
		if drops, x, y, z := s.cutLeashesOfBoat(it); c.finishPlayerLeashShear(it.w, drops, x, y, z, hand) {
			return true, nil
		}
	}
	if c.pluginListening(pluginruntime.PlayerLeashEntity) {
		s.boatsMu.Lock()
		untie := !it.boat.Dead && it.holder == c.player.EntityID
		tie := !untie && !it.boat.Dead && item == registry.ItemLead && !playerIDs[it.holder]
		s.boatsMu.Unlock()
		if (untie || tie) && !c.leashAllowed(it.uuid, c.player.UUID, untie) {
			return true, nil
		}
	}
	s.boatsMu.Lock()
	if it.boat.Dead {
		s.boatsMu.Unlock()
		return false, nil
	}
	if it.holder == c.player.EntityID {
		c.useSwing = swingPredicted
		it.untie()
		s.boatsMu.Unlock()
		if c.player.GameMode() != protocol.GameModeCreative {
			s.dropLeadItem(it.w, it.boat.X, it.boat.Y, it.boat.Z)
		}
		s.broadcastWorld(it.w, protocol.IDPlaySetEntityLink, leashLinkPayload(it.boat.ID, 0))
		s.broadcastSoundID(it.w,
			knotSoundUntied, protocol.SoundCategoryNeutral, it.boat.X, it.boat.Y, it.boat.Z, 1.0, 1.0)

		return true, nil
	}
	if item != registry.ItemLead || playerIDs[it.holder] {
		s.boatsMu.Unlock()
		return false, nil
	}
	left := it.holder
	it.tie(c.player.EntityID, leashRef{holder: c.player.UUID})
	w, x, y, z, id := it.w, it.boat.X, it.boat.Y, it.boat.Z, it.boat.ID
	s.boatsMu.Unlock()

	if left != 0 {
		s.dropLeadItem(w, x, y, z)
		s.broadcastWorld(w, protocol.IDPlaySetEntityLink, leashLinkPayload(id, 0))
	}
	s.broadcastWorld(w, protocol.IDPlaySetEntityLink, leashLinkPayload(id, c.player.EntityID))
	s.broadcastSoundID(w,
		knotSoundTied, protocol.SoundCategoryNeutral, x, y, z, 1.0, 1.0)

	c.useSwing = swingServer
	if c.player.GameMode() != protocol.GameModeCreative {
		if err := c.consumeHeld(hand); err != nil {
			return true, err
		}
	}
	if left != 0 {
		if knot := knotTracker.byID(s, w, left); knot != nil {
			s.discardEmptiedKnot(knot)
		}
	}
	return true, nil
}

func (s *Server) mountBoat(rider *client, it *boatEntity, force bool) bool {
	if !force && !rider.mountAllowed(it.uuid, true) {
		return false
	}
	if rider.minecart.Load() != nil {
		rider.dismountMinecart(false)
	}
	if rider.ridingMob() || rider.ridingCushion() {
		s.boatsMu.Lock()
		ok := !it.boat.Dead && !rider.player.Vitals().Dead &&
			(force || it.boat.CanTakePassenger(len(it.passengers), entity.BoatCapacity(it.kind)))
		s.boatsMu.Unlock()
		if !ok {
			return false
		}
		rider.dismountMob(false)
		rider.dismountCushion(false)
	}
	if old := rider.vehicle.Load(); old != nil {
		s.boatsMu.Lock()
		ok := old != it && !it.boat.Dead && !rider.player.Vitals().Dead &&
			(force || it.boat.CanTakePassenger(len(it.passengers), entity.BoatCapacity(it.kind)))
		s.boatsMu.Unlock()
		if !ok {
			return false
		}
		rider.dismountBoat(false)
	}
	s.boatsMu.Lock()
	if rider.vehicle.Load() != nil || rider.minecart.Load() != nil || rider.ridingCushion() ||
		rider.player.Vitals().Dead || it.boat.Dead ||
		(!force && !it.boat.CanTakePassenger(len(it.passengers), entity.BoatCapacity(it.kind))) {
		s.boatsMu.Unlock()
		return false
	}
	it.passengers = append(it.passengers, &boatPassenger{c: rider})
	hullRidersChanged()
	rider.vehicle.Store(it)
	count := len(it.passengers)
	type seat struct {
		c       *client
		x, y, z float64
	}
	seats := make([]seat, 0, count)
	for i, p := range it.passengers {
		if p.c == nil {
			continue
		}
		x, y, z := it.playerSeatOf(count, i)
		seats = append(seats, seat{c: p.c, x: x, y: y, z: z})
	}
	vehicleID := it.boat.ID
	ids := it.passengerIDs()
	w := it.w
	bx, by, bz := it.boat.X, it.boat.Y, it.boat.Z
	s.boatsMu.Unlock()

	s.gameEvent(w, rules.GameEventEntityMount, bx, by, bz, rider.gameEventContext(0))
	s.broadcastWorld(w, protocol.IDPlaySetPassengers,
		setPassengersPayload(vehicleID, ids))
	riders := make([]*client, len(seats))
	for i, st := range seats {
		pos := st.c.player.Position()
		pos.X, pos.Y, pos.Z = st.x, st.y, st.z
		st.c.move(pos, false)
		riders[i] = st.c
	}
	startedRidingAdvancements(riders)
	return true
}

func (c *client) stepOffBoat(seat player.Position) {
	if c.player.Vitals().Dead {
		return
	}
	seat.Yaw, seat.Pitch = c.player.Position().Yaw, c.player.Position().Pitch
	seat.OnGround = false
	c.move(seat, true)
	c.dismountTo(seat)
	c.updateAppearance(func(*player.Appearance) {})
}

func (c *client) dismountTo(pos player.Position) {
	if !c.clientLoaded() || c.player.Vitals().Dead {
		return
	}
	c.teleport(command.Move{
		Pos:         pos,
		RelYaw:      true,
		RelPitch:    true,
		DeltaX:      true,
		DeltaY:      true,
		DeltaZ:      true,
		RotateDelta: true,
	})
}

func (c *client) dismountBoat(step bool) {
	c.dismountMob(step)
	it := c.vehicle.Load()
	if it == nil {
		return
	}
	s := c.srv
	var ids []int32
	var vehicleID int32
	var broadcast bool
	var w *world.World
	var seat player.Position
	var bx, by, bz float64
	type rem struct {
		c       *client
		x, y, z float64
	}
	var rems []rem
	s.boatsMu.Lock()
	if i := slices.IndexFunc(it.passengers, func(p *boatPassenger) bool { return p.c == c }); i >= 0 {
		it.passengers = slices.Delete(it.passengers, i, i+1)
		hullRidersChanged()
		c.vehicle.Store(nil)
		if it.driver() == nil {
			it.boat.LeftPaddle, it.boat.RightPaddle = false, false
		}
		x, y, z := rules.BoatDismountSpot(it.w, it.boat.X, it.boat.Y, it.boat.Z,
			c.player.Position().Yaw, rules.PlayerDismountPoses)
		seat = player.Position{X: x, Y: y, Z: z}
		w = it.w
		bx, by, bz = it.boat.X, it.boat.Y, it.boat.Z
		vehicleID = it.boat.ID
		ids = it.passengerIDs()
		broadcast = true
		count := len(it.passengers)
		for j, p := range it.passengers {
			if p.c == nil {
				continue
			}
			rx, ry, rz := it.playerSeatOf(count, j)
			rems = append(rems, rem{c: p.c, x: rx, y: ry, z: rz})
		}
	}
	s.boatsMu.Unlock()
	if broadcast {
		s.gameEvent(w, rules.GameEventEntityDismount, bx, by, bz, c.gameEventContext(0))
		s.broadcastWorld(w, protocol.IDPlaySetPassengers,
			setPassengersPayload(vehicleID, ids))
		if step {
			c.stepOffBoat(seat)
		}
		for _, r := range rems {
			pos := r.c.player.Position()
			pos.X, pos.Y, pos.Z = r.x, r.y, r.z
			r.c.move(pos, false)
		}
	}
}

func (s *Server) moveBoat(rider *client, it *boatEntity, x, y, z float64, yaw float32, onGround bool) {
	s.boatsMu.Lock()
	if it.boat.Dead || it.driver() != rider {
		s.boatsMu.Unlock()
		return
	}
	if it.boat.MovedTooFar(it.firstX, it.firstY, it.firstZ, x, y, z) {
		back := player.Position{X: it.boat.X, Y: it.boat.Y, Z: it.boat.Z,
			Yaw: it.boat.Yaw, Pitch: 0}
		backID := vehicleMovePayload(back)
		s.boatsMu.Unlock()
		slog.Warn("boat moved too quickly", "player", rider.player.Name,
			"x", x, "y", y, "z", z)
		rider.send(protocol.IDPlayMoveVehicle, backID)
		return
	}
	boxAt := func(x, y, z float64) [6]float64 {
		x0, y0, z0, x1, y1, z1 := entity.BoatBoxAt(x, y, z)
		return [6]float64{x0, y0, z0, x1, y1, z1}
	}
	if it.w.CollidesAnew(boxAt(it.boat.X, it.boat.Y, it.boat.Z), boxAt(x, y, z)) {
		back := player.Position{X: it.boat.X, Y: it.boat.Y, Z: it.boat.Z,
			Yaw: it.boat.Yaw, Pitch: 0}
		backID := vehicleMovePayload(back)
		s.boatsMu.Unlock()
		slog.Warn("boat reported into the blocks", "player", rider.player.Name,
			"x", x, "y", y, "z", z)
		rider.send(protocol.IDPlayMoveVehicle, backID)
		return
	}
	fromX, fromY, fromZ := it.boat.X, it.boat.Y, it.boat.Z
	rider.noteMovement(x-it.boat.X, y-it.boat.Y, z-it.boat.Z)
	it.boat.SetPos(x, y, z)
	boatTracker.invalidatePistonGrid(s, it)
	it.boat.Yaw = yaw
	it.boat.OnGround = onGround
	movement := vehicleMovement{w: it.w, source: it.uuid, event: it.boat.RiddenMovement(it.w, fromX, fromY, fromZ)}
	type seat struct {
		c       *client
		x, y, z float64
	}
	var driverSeat seat
	var seats []seat
	for i, p := range it.passengers {
		if p.c == nil {
			continue
		}
		sx, sy, sz := it.playerSeatAt(len(it.passengers), i, x, y, z, yaw)
		if p.c == rider {
			driverSeat = seat{c: rider, x: sx, y: sy, z: sz}
			continue
		}
		seats = append(seats, seat{c: p.c, x: sx, y: sy, z: sz})
	}
	s.boatsMu.Unlock()
	s.emitVehicleMovement(movement)

	move := func(st seat) {
		pos := st.c.player.Position()
		pos.X, pos.Y, pos.Z = st.x, st.y, st.z
		pos.OnGround = onGround
		st.c.move(pos, false)
	}
	move(driverSeat)
	for _, st := range seats {
		move(st)
	}
}

func vehicleMovePayload(pos player.Position) []byte {
	var buf protocol.Buffer
	buf.PutF64(pos.X)
	buf.PutF64(pos.Y)
	buf.PutF64(pos.Z)
	buf.PutF32(pos.Yaw)
	buf.PutF32(pos.Pitch)
	return buf.Bytes()
}

func (c *client) attackBoat(target int32) {
	it := boatTracker.byID(c.srv, c.theWorld(), target)
	if it == nil || c.vehicle.Load() == it {
		return
	}
	pos := c.player.Position()
	c.srv.boatsMu.Lock()
	minX, minY, minZ, maxX, maxY, maxZ := it.boat.Box()
	snap := c.srv.snapshotOf(&boatEntityOps, it, nil)
	c.srv.boatsMu.Unlock()
	if !c.withinAttackRange(minX, minY, minZ, maxX, maxY, maxZ) {
		return
	}
	held := c.heldItem(protocol.HandMain)
	blow, ok := c.prepareAttack(held, it.entityTypeID(), false, snapshotLoot(snap))
	if !ok {
		return
	}

	s := c.srv
	landed, metadata := s.boatHurt(it, blow.damage, blow.context.DamageType, c.player.GameMode() == protocol.GameModeCreative, c.player.EntityID)

	if metadata != nil {
		s.broadcastWorld(c.theWorld(), protocol.IDPlayEntityMetadata, metadata)
	}
	if !landed {
		return
	}
	if entity.IsChestBoat(it.kind) && c.player.GameMode() != protocol.GameModeCreative {
		s.boatsMu.Lock()
		dead := it.boat.Dead
		s.boatsMu.Unlock()
		if dead {
			c.angerPiglinsOnChestVehicleBreak(c.theWorld())
		}
	}
	extra := rules.AttackKnockback(rules.EnchantedKnockback(held, &blow.context, c.attackKnockbackBase()), blow.feedback.Knockback)
	if extra > 0 {
		vx, vy, vz := rules.ExtraKnockbackPush(float64(pos.Yaw), extra)
		s.pushBoat(it, vx, vy, vz)
	}
	c.endSprintAfterKnockback(extra)
	if blow.feedback.Sweep {
		c.sweepHurt(c.theWorld(), held, blow.baseDamage, it.boat.ID, minX, minY, minZ, maxX, maxY, maxZ, blow.strength)
	}
	c.landedBlowFeedback(blow.feedback, it.boat.ID)
	c.finishMeleeItemEffects(held, blow.context, c.player.Vitals().FallDistance, false)
	c.exhaust(rules.AttackExhaustion)
}

func (s *Server) pushBoat(it *boatEntity, vx, vy, vz float64) {
	s.boatsMu.Lock()
	if !it.boat.Dead {
		it.boat.Push(vx, vy, vz)
	}
	s.boatsMu.Unlock()
}

func boatShakeMetadata(b *entity.Boat) []byte {
	return boatMetadataFields(b, 0, false, customName{}, false, false, false, true, true, b.HurtDamage != 0, false, false, false, false)
}

type boatProjectileBlow struct {
	hitSound   registry.Sound
	damageType registry.DamageType
	w          *world.World
	boatID     int32
	damage     float64
	dropless   bool
	arrow      *arrowEntity

	ownerID int32
	fire    bool
	speedSq float64
}

func (s *Server) boatHurt(it *boatEntity, damage float64, damageType registry.DamageType, dropless bool, attacker int32) (landed bool, metadata []byte) {
	s.boatsMu.Lock()
	landed = it.boat.Hurt(damage, damageType, dropless)
	if landed && !it.boat.Dead {
		now := boatShownOf(it)
		for _, was := range it.tracked.all() {
			was.own.hurtTime, was.own.hurtDir, was.own.hurtDamage = now.hurtTime, now.hurtDir, now.hurtDamage
		}
		metadata = boatShakeMetadata(it.boat)
	}
	x, y, z := it.boat.X, it.boat.Y, it.boat.Z
	s.boatsMu.Unlock()
	if landed {
		s.gameEvent(it.w, rules.GameEventEntityDamage, x, y, z, s.attackerEventContext(attacker))
	}
	return landed, metadata
}

func (s *Server) boatProjectileHit(blow boatProjectileBlow) bool {
	it := boatTracker.byID(s, blow.w, blow.boatID)
	if it == nil {
		return s.minecartProjectileHit(blow)
	}
	landed, metadata := s.boatHurt(it, blow.damage, blow.damageType, blow.dropless, blow.ownerID)
	if metadata != nil {
		s.broadcastWorld(blow.w, protocol.IDPlayEntityMetadata, metadata)
	}
	return landed
}

func (s *Server) boatSnapshots(reach *thrownReach) (byWorld map[*world.World][]entity.ArrowTarget, ids map[int32]bool, roots map[int32]int32) {
	byWorld, ids, roots = s.boatHullSnapshots(reach)
	cartWorlds, cartIDs, cartRoots := s.minecartSnapshots(reach)
	if cartIDs == nil {
		return byWorld, ids, roots
	}
	if byWorld == nil {
		return cartWorlds, cartIDs, cartRoots
	}
	for w, ts := range cartWorlds {
		byWorld[w] = append(byWorld[w], ts...)
	}
	maps.Copy(ids, cartIDs)
	maps.Copy(roots, cartRoots)
	return byWorld, ids, roots
}

type hullReach struct {
	w   *world.World
	box [6]float64
}

func (s *Server) boatSnapshotsNear(reaches []hullReach) (byWorld map[*world.World][]entity.ArrowTarget, ids map[int32]bool, roots map[int32]int32) {
	areas := make([]chunkArea, len(reaches))
	total := int64(0)
	for i := range reaches {
		a, ok := chunkAreaOf(&reaches[i].box)
		total += int64(a.maxX-a.minX+1) * int64(a.maxZ-a.minZ+1)
		if !ok || total > 256 {
			return s.boatSnapshots(nil)
		}
		areas[i] = a
	}
	byWorld = make(map[*world.World][]entity.ArrowTarget)
	ids = make(map[int32]bool)
	add := func(w *world.World, t entity.ArrowTarget) {
		if !ids[t.EntityID] {
			ids[t.EntityID] = true
			byWorld[w] = append(byWorld[w], t)
		}
	}
	roots = s.hullRootsCached()
	s.boatsMu.Lock()
	for i, r := range reaches {
		bodiesInChunks(&s.boatChunks, nil, &areas[i], func(it *boatEntity) bool {
			if it.w == r.w && !it.boat.Dead {
				add(it.w, entity.BoatTarget(it.boat.ID, it.entityTypeID(), it.boat))
			}
			return true
		})
	}
	s.boatsMu.Unlock()
	s.minecartsMu.Lock()
	for i, r := range reaches {
		bodiesInChunks(&s.minecartChunks, nil, &areas[i], func(it *minecartEntity) bool {
			if it.w == r.w && !it.cart.Dead {
				add(it.w, entity.MinecartTarget(it.cart.ID, it.entityTypeID(), it.cart))
			}
			return true
		})
	}
	s.minecartsMu.Unlock()
	return byWorld, ids, roots
}

// Call under the hull lock after changing the passenger list.
var hullRiderEpoch atomic.Uint64

func hullRidersChanged() { hullRiderEpoch.Add(1) }

func (it *boatEntity) clearPassengers() {
	it.passengers = nil
	hullRidersChanged()
}

type hullRoots struct {
	mu    sync.Mutex
	epoch uint64
	built bool
	roots map[int32]int32
}

func (s *Server) hullRootsCached() map[int32]int32 {
	c := &s.hullRoots
	c.mu.Lock()
	defer c.mu.Unlock()
	epoch := hullRiderEpoch.Load()
	if c.built && c.epoch == epoch {
		return c.roots
	}
	var roots map[int32]int32
	root := func(id, hull int32) {
		if roots == nil {
			roots = make(map[int32]int32)
		}
		roots[id] = hull
	}
	s.boatsMu.Lock()
	for _, it := range s.boats {
		if it.boat.Dead {
			continue
		}
		for _, p := range it.passengers {
			if p.c != nil {
				root(p.c.player.EntityID, it.boat.ID)
			} else if p.ent != nil {
				root(p.ent.mob.ID, it.boat.ID)
			}
		}
	}
	s.boatsMu.Unlock()
	s.minecartsMu.Lock()
	for _, it := range s.minecarts {
		if !it.cart.Dead {
			for _, p := range it.passengers {
				root(p.player.EntityID, it.cart.ID)
			}
		}
	}
	s.minecartsMu.Unlock()
	c.epoch, c.built, c.roots = epoch, true, roots
	return roots
}

func (s *Server) boatHullSnapshots(reach *thrownReach) (byWorld map[*world.World][]entity.ArrowTarget, ids map[int32]bool, roots map[int32]int32) {
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	if len(s.boats) == 0 {
		return nil, nil, nil
	}
	byWorld = make(map[*world.World][]entity.ArrowTarget)
	ids = make(map[int32]bool)
	roots = make(map[int32]int32)
	for it := range reachedBodies(reach, s.boats, &s.boatChunks, func(e *boatEntity) *world.World { return e.w }) {
		if it.boat.Dead {
			continue
		}
		byWorld[it.w] = append(byWorld[it.w], entity.BoatTarget(it.boat.ID, it.entityTypeID(), it.boat))
		ids[it.boat.ID] = true
		for _, p := range it.passengers {
			if p.c != nil {
				roots[p.c.player.EntityID] = it.boat.ID
			} else if p.ent != nil {
				roots[p.ent.mob.ID] = it.boat.ID
			}
		}
	}
	for _, ts := range byWorld {
		sortReached(reach, ts)
	}
	return byWorld, ids, roots
}

func (s *Server) killBoat(it *boatEntity) {
	s.boatsMu.Lock()
	if !it.boat.Dead {
		it.boat.Dead = true
		it.boat.NoLoot = true
		it.scoresSettled = true
		s.entityDestroyed(it.uuid)
	}
	s.boatsMu.Unlock()
}

func (s *Server) teleportBoat(it *boatEntity, to player.Position, yaw float32, by string, move command.Move) {
	type riderSeat struct {
		c       *client
		x, y, z float64
	}
	var riders []riderSeat
	boatTracker.teleport(s, it, func() {
		// A teleport during the block entity pass invalidates the column snapshot.
		s.minecartsMu.Lock()
		s.invalidateCartColumnsLocked()
		s.minecartsMu.Unlock()
		it.boat.SetPos(to.X, to.Y, to.Z)
		it.boat.Yaw, it.look.pitch = yaw, to.Pitch
		it.boat.VX, it.boat.VY, it.boat.VZ = move.Carry(it.boat.VX, it.boat.VY, it.boat.VZ)
		if move.Command {
			it.boat.OnGround = true
		}
		it.firstX, it.firstY, it.firstZ = to.X, to.Y, to.Z
		for i, p := range it.passengers {
			if p.c != nil {
				x, y, z := it.playerSeatAt(len(it.passengers), i, to.X, to.Y, to.Z, yaw)
				riders = append(riders, riderSeat{c: p.c, x: x, y: y, z: z})
			}
		}
	})
	for _, r := range riders {
		pos := r.c.player.Position()
		pos.X, pos.Y, pos.Z = r.x, r.y, r.z
		r.c.move(pos, false)
	}
	logTeleported("boat", to, by)
}

func (s *Server) boatTwinAt(src *boatEntity, to *dimension, pos player.Position) *boatEntity {
	twin := &boatEntity{
		boat:  entity.NewBoat(s.nextEntity(), pos.X, pos.Y, pos.Z, 0),
		uuid:  src.uuid,
		w:     to.w,
		kind:  src.kind,
		cargo: src.cargo,

		lootTable: src.lootTable,
		lootSeed:  src.lootSeed,
		tags:      nbt.NewStringSet(src.tags.Values()),

		custom: src.custom,
		look:   src.look,

		leash: src.leash,
	}
	twin.boat.NoGravity = src.boat.NoGravity
	twin.boat.Invulnerable = src.boat.Invulnerable
	twin.boat.FireTicks = src.boat.FireTicks
	twin.boat.TicksFrozen = src.boat.TicksFrozen
	twin.portal.Cooldown = src.portal.Cooldown
	twin.firstX, twin.firstY, twin.firstZ = pos.X, pos.Y, pos.Z
	if entity.IsChestBoat(src.kind) && twin.cargo == nil {
		twin.cargo = make([]protocol.ItemStack, entity.BoatCargoSlots)
	}
	return twin
}

// Take the vehicle and mob locks separately.
func (c *client) savedVehicle(take bool) nbt.Compound {
	s := c.srv
	boat := c.vehicle.Load()
	cart := c.minecart.Load()
	var root *mobEntity
	var attach uuid.UUID
	if pending := c.vehicleOnJoin.Load(); pending != nil {
		if take {
			c.vehicleOnJoin.Store(nil)
		}
		return *pending
	}
	if seat := c.cushion.Load(); seat != nil {
		return c.savedCushion(seat, take)
	}
	if boat != nil {
		attach = boat.uuid
	} else if cart != nil {
		attach = cart.uuid
	} else if ent := c.mount.Load(); ent != nil {
		s.mobsMu.Lock()
		attach, root = ent.uuid, ent
		book := s.herdOf(ent.w).book
		for root.mob.Vehicle != nil && book[root.mob.Vehicle] != nil {
			root = book[root.mob.Vehicle]
		}
		if boat = root.vehicle; boat != nil {
			root = nil
		} else if cart = root.cart; cart != nil {
			root = nil
		}
		s.mobsMu.Unlock()
	} else {
		return nil
	}

	var tag nbt.CompoundTag
	players := 0
	var mobs []*mobEntity
	var w *world.World
	if boat != nil {
		s.boatsMu.Lock()
		if boat.boat.Dead {
			s.boatsMu.Unlock()
			return nil
		}
		for _, p := range boat.passengers {
			if p.c != nil {
				players++
			} else if p.ent != nil {
				mobs = append(mobs, p.ent)
			}
		}
		tag, w = boatTag(boat), boat.w
		s.boatsMu.Unlock()
	} else if cart != nil {
		s.minecartsMu.Lock()
		if cart.cart.Dead {
			s.minecartsMu.Unlock()
			return nil
		}
		players = len(cart.passengers)
		mobs = append(mobs, cart.mobs...)
		tag, w = minecartTag(cart), cart.w
		s.minecartsMu.Unlock()
	} else {
		mobs, w = []*mobEntity{root}, root.w
	}

	s.mobsMu.Lock()
	if root != nil && root.mob.Discarded {
		s.mobsMu.Unlock()
		return nil
	}
	book := s.herdOf(w).book
	var tree []*mobEntity
	for _, m := range mobs {
		tree = appendRideTree(tree, m, book)
	}
	for _, m := range tree {
		players += len(m.playersAboard())
	}
	if players != 1 {
		s.mobsMu.Unlock()
		return nil
	}
	if root != nil {
		tag = mobTagIn(root, book)
	} else if len(mobs) > 0 {
		carried, _ := nbt.Get[nbt.List](tag.Entries(), "Passengers")
		list := nbt.List{Elem: nbt.TypeCompound, Items: slices.Clone(carried.Items)}
		for _, m := range mobs {
			list.Items = append(list.Items, mobTagIn(m, book))
		}
		tag.Set("Passengers", list)
	}
	if take {
		for _, m := range tree {
			m.vehicle = nil
			m.cart = nil
			m.mob.RidesVehicle = false
			m.mob.Discarded = true
		}
	}
	s.mobsMu.Unlock()

	if take && boat != nil {
		s.boatsMu.Lock()
		boat.boat.Dead = true
		boat.boat.NoLoot = true
		boat.scoresSettled = true // vanilla: RemovalReason.UNLOADED_WITH_PLAYER
		boat.cargo = nil
		s.boatsMu.Unlock()
	} else if take && cart != nil {
		s.minecartsMu.Lock()
		cart.cart.Dead = true
		cart.cart.NoLoot = true
		cart.scoresSettled = true // vanilla: RemovalReason.UNLOADED_WITH_PLAYER
		cart.cargo = vehicleCargo{}
		cart.passengers = nil
		hullRidersChanged()
		cart.mobs = nil
		s.minecartsMu.Unlock()
		c.minecart.Store(nil)
	}
	return nbt.Compound{"Attach": nbt.UUIDToIntArray(attach), "Entity": tag}
}

func appendRideTree(tree []*mobEntity, ent *mobEntity, book map[*entity.Mob]*mobEntity) []*mobEntity {
	tree = append(tree, ent)
	for _, p := range ent.mob.Passengers {
		if pe, ok := book[p]; ok {
			tree = appendRideTree(tree, pe, book)
		}
	}
	return tree
}

func savedRideHolds(compound nbt.Compound, identity uuid.UUID) bool {
	if id, ok := entityUUIDOfTag(compound); ok && id == identity {
		return true
	}
	list, _ := nbt.Get[nbt.List](compound, "Passengers")
	for _, item := range list.Items {
		if p, ok := nbt.CompoundView(item); ok && savedRideHolds(p, identity) {
			return true
		}
	}
	return false
}

func (s *Server) remountSavedVehicle(c *client, dim *dimension, saved nbt.Compound) {
	entity, ok := nbt.Get[nbt.Compound](saved, "Entity")
	if !ok {
		return
	}
	attach, ok := nbt.UUIDField(saved, "Attach")
	if !ok || !savedRideHolds(entity, attach) {
		return
	}
	identity, ok := entityUUIDOfTag(entity)
	if !ok {
		return
	}
	if x, y, z, ok := entityPositionOfTag(entity); ok {
		s.wakeArrivalChunk(dim, world.SpawnPos{
			X: rules.BlockOf(x), Y: rules.BlockOf(y), Z: rules.BlockOf(z),
		})
	} else {
		return
	}
	id, _ := nbt.Get[nbt.String](entity, "id")
	if isCushionTag(id) {
		s.remountSavedCushion(c, dim.w, entity, identity)
		return
	}
	if isMobTag(id) {
		if s.raiseSavedMob(dim.w, entity) != nil {
			s.seatOnSavedMob(c, dim.w, attach)
		}
		return
	}
	if isMinecartTag(id) {
		s.remountSavedMinecart(c, dim.w, entity, identity, attach)
		return
	}
	s.boatsMu.Lock()
	var standing *boatEntity
	for _, it := range s.boats {
		if it.uuid == identity && !it.boat.Dead {
			standing = it
			break
		}
	}
	s.boatsMu.Unlock()
	if standing == nil {
		if standing = boatOfTag(s, dim.w, entity); standing == nil {
			return
		}
		var woken wakeResult
		woken.collectTeam(entity)
		list, _ := nbt.Get[nbt.List](entity, "Passengers")
		var mobs []nbt.Compound
		for _, item := range list.Items {
			if p, ok := nbt.CompoundView(item); ok {
				if id, _ := nbt.Get[nbt.String](p, "id"); isMobTag(id) {
					mobs = append(mobs, p)
				} else {
					woken.collectTeams(p, nil)
					standing.carriedPassengers = append(standing.carriedPassengers, withoutTeam(p))
				}
			}
		}
		s.registerBoat(standing)
		for _, t := range woken.teams {
			s.joinTagTeam(t)
		}
		for _, p := range mobs {
			if ent := s.raiseSavedMob(dim.w, p); ent != nil {
				s.mountMobOnBoat(ent, standing)
			}
		}
	}
	if attach == identity {
		s.mountBoat(c, standing, false)
		return
	}
	s.seatOnSavedMob(c, dim.w, attach)
}

func (c *client) savedVehicleChunkSent(saved nbt.Compound) bool {
	root, ok := nbt.Get[nbt.Compound](saved, "Entity")
	if !ok {
		return true
	}
	x, _, z, ok := entityPositionOfTag(root)
	if !ok {
		return true
	}
	return c.tracks(c.dimension().w, world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)})
}

func (c *client) sendBoatEntities() error {
	k := boatTracker
	k.pairing = boatJoinPairing
	return k.sendJoin(c)
}

func (s *Server) cutLeashesOfBoat(it *boatEntity) (drops []mobLeashDrop, x, y, z float64) {
	s.boatsMu.Lock()
	if it.boat.Dead {
		s.boatsMu.Unlock()
		return nil, 0, 0, 0
	}
	w, id := it.w, it.boat.ID
	x, y, z = it.boat.X, it.boat.Y, it.boat.Z
	if it.holder != 0 {
		drops = append(drops, mobLeashDrop{w: w, mobID: id, holder: it.untie(), x: x, y: y, z: z})
	}
	s.boatsMu.Unlock()
	// boatsMu is taken with no other server lock held, so mobsMu waits.
	s.mobsMu.Lock()
	drops = s.cutHeldLeashesLocked(w, id, x, y+0.5*entity.BoatHeight, z, drops)
	s.mobsMu.Unlock()
	return drops, x, y, z
}

func (s *Server) boatsIn(w *world.World, minX, minY, minZ, maxX, maxY, maxZ float64) []*boatEntity {
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	var in []*boatEntity
	for _, it := range s.boats {
		b := it.boat
		if it.w == w && !b.Dead &&
			b.X-entity.BoatHalfWidth < maxX && b.X+entity.BoatHalfWidth > minX &&
			b.Z-entity.BoatHalfWidth < maxZ && b.Z+entity.BoatHalfWidth > minZ &&
			b.Y < maxY && b.Y+entity.BoatHeight > minY {
			in = append(in, it)
		}
	}
	return in
}

func settleFrozenBoat(it *boatEntity, watchers []trackingWatcher, near *nearbyPlayers, tick uint64, out *trackSends) {
	body := boatTracker.body(it)
	still, prevTick := body.stillSince(tick)
	for _, i := range body.watchers(near) {
		wh := watchers[i]
		if wh.c.theWorld() != it.w {
			continue // crossed to another dimension since the snapshot
		}
		body.settleOrTold(wh, still, prevTick, out)
	}
}
