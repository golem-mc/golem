package server

import (
	"log/slog"
	"math"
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

// Take the falling-block lock below the player list lock and separately from entity locks.

type fallingEntity struct {
	bodySeat
	fb   *entity.FallingBlock
	w    *world.World
	uuid uuid.UUID

	bodyTrack[struct{}]

	portal rules.EntityPortal

	tags nbt.StringSet

	custom customName
	look   entityLook
}

var fallingTracker = trackedKind[*fallingEntity, struct{}]{
	trackWorldChunks: true,

	admitsType:       func(typ string) bool { return typ == fallingEntityID },
	invalidatePiston: func(dim *dimension) { dim.pistons.fallings.built = false },
	pistonBit:        pistonFallings,

	rangeChunks: registry.EntityTypeFallingBlock.Size().TrackingRange,
	interval:    registry.EntityTypeFallingBlock.Size().UpdateInterval,
	lock:        func(s *Server) *sync.Mutex { return &s.fallingMu },
	list:        func(s *Server) *[]*fallingEntity { return &s.fallings },
	chunks:      func(s *Server) *entity.ChunkIndex[*fallingEntity] { return &s.fallingChunks },
	filing:      func(it *fallingEntity) *entity.Filing { return &it.fb.Filing },
	uuid:        func(it *fallingEntity) uuid.UUID { return it.uuid },
	track:       func(it *fallingEntity) *bodyTrack[struct{}] { return &it.bodyTrack },
	world:       func(it *fallingEntity) *world.World { return it.w },
	id:          func(it *fallingEntity) int32 { return it.fb.ID },
	dead:        func(it *fallingEntity) bool { return it.fb.Dead },
	pose: func(it *fallingEntity) bodyPose {
		fb := it.fb
		return bodyPose{x: fb.X, y: fb.Y, z: fb.Z, vx: fb.VX, vy: fb.VY, vz: fb.VZ, onGround: fb.OnGround}
	},
	pairing: fallingPairing,
	seat:    (*fallingEntity).riderSeat,
}

type fallingHurt struct {
	w                *world.World
	id               int32
	x, y, z          float64
	name             string
	damage           float64
	damageType       registry.DamageType
	minX, minY, minZ float64
	maxX, maxY, maxZ float64
}

func (s *Server) hurtFallingVictims(h fallingHurt) {
	cause := &damageCause{entityID: h.id, x: h.x, y: h.y, z: h.z,
		killer: &rules.Killer{Name: protocol.Text{Text: h.name}}}

	s.mu.RLock()
	var clients []*client
	for _, c := range s.clients {
		if c.theWorld() == h.w {
			clients = append(clients, c)
		}
	}
	s.mu.RUnlock()
	for _, c := range clients {
		minX, minY, minZ, maxX, maxY, maxZ := c.Box()
		if !boxHits(h.minX, h.minY, h.minZ, h.maxX, h.maxY, h.maxZ,
			minX, minY, minZ, maxX, maxY, maxZ) {
			continue
		}
		if landed, _ := c.hurt(h.damage, h.damageType, cause); landed {
			c.knockbackFromPoint(h.w, h.x, h.y, h.z, syncVelocityAfterTravel)
		}
	}

	s.lockTick(&s.mobsMu)
	var hits []*entity.Mob
	for _, m := range s.herdOf(h.w).herd {
		if m.Dead {
			continue
		}
		mobMinX, mobMinY, mobMinZ, mobMaxX, mobMaxY, mobMaxZ := m.BlastBox()
		if !boxHits(h.minX, h.minY, h.minZ, h.maxX, h.maxY, h.maxZ,
			mobMinX, mobMinY, mobMinZ, mobMaxX, mobMaxY, mobMaxZ) {
			continue
		}
		from := entity.HitSource{X: h.x, Y: h.y, Z: h.z, Eye: h.y + float64(float32(0.98)*float32(0.85))}
		if m.HurtByFallFrom(h.damage, h.damageType, h.x, h.z, &from) {
			hits = append(hits, m)
		}
	}
	s.unlockTick(&s.mobsMu)

	for _, m := range hits {
		s.broadcastWorld(h.w, protocol.IDPlayDamageEvent,
			damageEventPayload(m.ID, h.damageType, causeEntityID(cause), causeEntityID(cause)))
		s.broadcastWorld(h.w, protocol.IDPlayHurtAnimation,
			hurtAnimationPayload(m.ID, float32(math.Atan2(-(h.x-m.X), h.z-m.Z)*180/math.Pi)))
	}
}

func boxHits(aMinX, aMinY, aMinZ, aMaxX, aMaxY, aMaxZ, bMinX, bMinY, bMinZ, bMaxX, bMaxY, bMaxZ float64) bool {
	return aMinX < bMaxX && aMaxX > bMinX &&
		aMinY < bMaxY && aMaxY > bMinY &&
		aMinZ < bMaxZ && aMaxZ > bMinZ
}

func (s *Server) tickFallingBlocks() {
	s.lockTick(&s.fallingMu)
	none := len(s.fallings) == 0
	s.unlockTick(&s.fallingMu)
	if none {
		return
	}
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()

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

	var out trackSends
	removals := make(map[*world.World][]int32)

	type landing struct {
		w       *world.World
		x, y, z int32
		state   uint16
		silent  bool
	}
	type drop struct {
		w      *world.World
		ev     entity.FallingEvent
		silent bool
	}
	var (
		landings     []landing
		bodyLandings []bodyLanding
		drops        []drop
		hurts        []fallingHurt
		spawnBreaks  []landing
		ores         []cellSpot
		spawnCells   []entity.Waypoint
	)

	colliders := s.collidersByWorld(fallingCollisions, moversOf(s, &s.fallingMu, &s.fallings, func(it *fallingEntity) (*world.World, float64, float64) { return it.w, it.fb.X, it.fb.Z }))
	gate := s.newEntityGate()
	var held []*fallingEntity
	defer func() { fallingTracker.dormantPass(s, held) }()
	s.lockTick(&s.fallingMu)
	type fallingPortalTravel struct {
		it   *fallingEntity
		kind rules.PortalKind
	}
	var travels []fallingPortalTravel
	var gates []gatewayTouch
	portalAlive := s.fallings[:0]
	for _, it := range s.fallings {
		if it.fb.Dead {
			fallingTracker.unfile(it)
			continue
		}
		if it.riding() {
			portalAlive = append(portalAlive, it)
			continue
		}
		state, kind, due := gate.stepPortal(it.w, it.fb.X, it.fb.Y, it.fb.Z, &it.portal, portalCooldownTicks)
		s.notePortalTouch(nil, it.uuid, it.w, it.fb.X, it.fb.Y, it.fb.Z, state)
		if !due {
			if state == rules.EndGatewayState {
				gatewayTouchAt(&gates, it.w, it.fb.X, it.fb.Y, it.fb.Z, gatewayTouch{
					mu: &s.fallingMu, portal: &it.portal, cooldown: portalCooldownTicks,
					move: func(to player.Position) { s.gatewayMoveFalling(it, to) },
				})
			}
			portalAlive = append(portalAlive, it)
			continue
		}
		fallingTracker.unfile(it)
		travels = append(travels, fallingPortalTravel{it: it, kind: kind})
	}
	s.fallings = portalAlive

	alive := s.fallings[:0]
	for _, it := range s.fallings {
		if it.fb.Dead {
			fallingTracker.unfile(it)
			continue // the landing happened before this tick
		}
		if !gate.ticks(it.w, it.fb.X, it.fb.Z) {
			held = append(held, it)
			alive = append(alive, it)
			continue
		}
		var events []entity.FallingEvent
		if it.riding() {
			events = it.fb.RideTick(colliders[it.w])
		} else {
			events = it.fb.Step(colliders[it.w])
		}
		if it.fb.LandedFall > 0 {
			it.fb.LandedFall = 0
			bodyLandings = append(bodyLandings, bodyLanding{w: it.w, x: it.fb.X, y: it.fb.Y, z: it.fb.Z, halfWidth: entity.FallingHalfWidth})
		}
		spawnCells = it.fb.FrogspawnInside(it.w, spawnCells)
		for _, p := range spawnCells {
			spawnBreaks = append(spawnBreaks, landing{w: it.w, x: p.X, y: p.Y, z: p.Z})
		}

		if it.fb.Dead {
			for _, ev := range events {
				switch ev.Kind {
				case entity.FallingLanded:
					landings = append(landings, landing{w: it.w, x: ev.X, y: ev.Y, z: ev.Z, state: ev.State, silent: it.look.silent})
				case entity.FallingDropped, entity.FallingBroken:
					drops = append(drops, drop{w: it.w, ev: ev, silent: it.look.silent})
				case entity.FallingSteppedOnRedstoneOre:
					ores = append(ores, cellSpot{it.w, ev.X, ev.Y, ev.Z})
				case entity.FallingHurt:
					minX, minY, minZ, maxX, maxY, maxZ := it.fb.HurtBox()
					name, _, _ := registry.BlockStateName(it.fb.BlockState)
					hurts = append(hurts, fallingHurt{
						w: it.w, id: it.fb.ID, x: it.fb.X, y: it.fb.Y, z: it.fb.Z,
						name: "Falling " + itemEnglishName(name), damage: ev.Damage, damageType: ev.DamageType,
						minX: minX, minY: minY, minZ: minZ, maxX: maxX, maxY: maxY, maxZ: maxZ,
					})
				}
			}
			removals[it.w] = append(removals[it.w], it.fb.ID)
			s.entityDestroyed(it.uuid)
			fallingTracker.unfile(it)
			continue
		}

		body := fallingTracker.body(it)
		mt := body.schedule(false)
		still, prevTick := body.stillSince(tick)
		frozen := it.frozenDelta(it.fb.ID, it.fb.TicksFrozen)
		for _, i := range body.watchers(near[it.w]) {
			wh := watchers[it.w][i]
			c := wh.c
			if c.theWorld() != it.w {
				continue // crossed to another dimension since the snapshot
			}
			was, seen := body.settleOrTold(wh, still, prevTick, &out)
			if seen && frozen != nil {
				out.moves.add(c, outbound{id: protocol.IDPlayEntityMetadata, data: frozen})
			}
			if seen && mt.gate {
				body.moveTold(was, c, mt, &out)
			}
		}
		if it.fb.Dead {
			fallingTracker.unfile(it)
		} else {
			alive = append(alive, it)
		}
	}
	s.fallings = alive
	s.unlockTick(&s.fallingMu)
	s.runBodyLandings(bodyLandings)

	for _, p := range spawnBreaks {
		if registry.BlockOf(p.w.BlockAt(p.x, p.y, p.z)) == registry.BlockFrogspawn {
			s.setBlockAndTell(p.w, p.x, p.y, p.z, registry.BlockAir.DefaultState())
		}
	}
	for _, o := range ores {
		s.lightRedstoneOre(o.w, o.x, o.y, o.z)
	}
	for _, h := range hurts {
		s.hurtFallingVictims(h)
	}

	for _, l := range landings {
		old := l.w.BlockAt(l.x, l.y, l.z)
		if !l.w.SetBlock(l.x, l.y, l.z, l.state) {
			slog.Warn("a falling block could not place itself in its own world", "x", l.x, "y", l.y, "z", l.z)
			continue
		}
		s.updateNeighborShapes(l.w, l.x, l.y, l.z)
		wake, effects, primes := s.physicsFor(l.w).NotifyChanged(l.x, l.y, l.z, old)
		changes := append([]world.BlockChange{{X: l.x, Y: l.y, Z: l.z, State: l.state}}, wake...)
		for _, e := range effects {
			s.tellEffect(l.w, e)
		}
		for _, t := range primes {
			s.primeTNT(l.w, t)
		}
		s.tellBlockChanges(l.w, changes)
		s.broadcastBlockChunkExcept(l.w, nil, l.x, l.z, protocol.IDPlayAddTransientBlock,
			blockUpdate(l.x, l.y, l.z, l.w.BlockAt(l.x, l.y, l.z)))
		if event, ok := registry.BlockOf(l.state).FallingLandEvent(); ok && !l.silent {
			s.broadcastLevelEvent(l.w, event, l.x, l.y, l.z, 0)
		}
	}

	for w, ids := range removals {
		s.broadcastWorld(w, protocol.IDPlayRemoveEntities, removeEntitiesPayload(ids))
	}

	for _, d := range drops {
		if d.ev.Kind == entity.FallingBroken {
			if !d.silent {
				s.playFallingBroken(d.w, d.ev)
			}
		} else {
			s.spawnFallingDrop(d.w, d.ev)
		}
	}

	out.send()

	s.touchGateways(gates)
	for _, tr := range travels {
		s.finishFallingTravel(tr.it, tr.kind)
	}
}

func (s *Server) spawnFallingBlock(w *world.World, f world.FallingSpawn) *fallingEntity {
	id := s.nextEntity()
	it := &fallingEntity{
		fb: entity.NewFallingBlock(id, float64(f.X)+0.5, float64(f.Y), float64(f.Z)+0.5,
			0, 0, 0, f.State, s.entitySeed(id)),
		uuid: uuid.New(),
		w:    w,
	}
	it.fb.StartX, it.fb.StartY, it.fb.StartZ = f.X, f.Y, f.Z
	switch registry.BlockOf(f.State) {
	case registry.BlockSuspiciousSand, registry.BlockSuspiciousGravel:
		it.fb.CancelDrop = true
	}
	if f.HurtEntities {
		it.fb.SetHurtsEntities(f.FallHurtAmount, f.FallHurtMax)
	} else {
		switch registry.BlockOf(f.State) {
		case registry.BlockAnvil, registry.BlockChippedAnvil, registry.BlockDamagedAnvil:
			it.fb.SetHurtsEntities(2.0, 40)
		}
	}
	s.registerFalling(it)
	return it
}

func (s *Server) summonFallingBlock(w *world.World, x, y, z float64, tag nbt.Compound) (*fallingEntity, error) {
	compound := summonTag(tag, fallingEntityID, x, y, z)
	if woken, fresh := s.wakeChunkOnce(s.dimensionOfWorld(w),
		world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}); fresh {
		s.registerWake(woken)
	}
	pos := world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}
	w.Acquire(pos)
	it := fallingOfTag(s, w, compound)
	w.Release(pos)
	if it == nil {
		return nil, errNotSimulated
	}
	if s.summonDuplicate(it.uuid) {
		return nil, command.ErrDuplicateUUID
	}
	it.fb.SetPos(x, y, z)
	s.registerFalling(it)
	return it, nil
}

func (s *Server) registerFalling(it *fallingEntity) { fallingTracker.register(s, it) }

func fallingPairing(it *fallingEntity) []outbound {
	return it.seatPairing(spawnAndMetadata(fallingSpawnPayload(it), fallingMetadataPayload(it)))
}

func fallingMetadataPayload(it *fallingEntity) []byte {
	fb := it.fb
	flags := it.look.glowFlags()
	if fb.StartX == 0 && fb.StartY == 0 && fb.StartZ == 0 && !fb.NoGravity && fb.TicksFrozen == 0 && it.custom == (customName{}) && flags == 0 && !it.look.silent {
		return nil
	}
	var b protocol.Buffer
	b.PutVarInt(fb.ID)
	it.look.putSilent(&b, false)
	if flags != 0 {
		b.PutMetadata(protocol.MetadataIndexEntityFlags, protocol.MetadataByte)
		b.PutU8(flags)
	}
	if fb.NoGravity {
		b.PutMetadata(protocol.MetadataIndexNoGravity, protocol.MetadataBoolean)
		b.PutBool(true)
	}
	if fb.StartX != 0 || fb.StartY != 0 || fb.StartZ != 0 {
		b.PutMetadata(protocol.MetadataIndexFallingBlockStartPos, protocol.MetadataBlockPos)
		b.PutPosition(fb.StartX, fb.StartY, fb.StartZ)
	}
	if fb.TicksFrozen != 0 {
		b.PutMetadata(protocol.MetadataIndexTicksFrozen, protocol.MetadataVarInt)
		b.PutVarInt(int32(fb.TicksFrozen))
	}
	it.custom.putMetadata(&b, customName{})
	b.EndMetadata()
	return b.Bytes()
}

func fallingFields(it *fallingEntity) metaFields {
	fb := it.fb
	var m metaFields
	it.look.addSilentField(&m)
	m.add(protocol.MetadataIndexEntityFlags, protocol.MetadataByte, func(b *protocol.Buffer) { b.PutU8(it.look.glowFlags()) })
	m.add(protocol.MetadataIndexNoGravity, protocol.MetadataBoolean, func(b *protocol.Buffer) { b.PutBool(fb.NoGravity) })
	m.add(protocol.MetadataIndexTicksFrozen, protocol.MetadataVarInt, func(b *protocol.Buffer) { b.PutVarInt(int32(fb.TicksFrozen)) })
	m.add(protocol.MetadataIndexFallingBlockStartPos, protocol.MetadataBlockPos, func(b *protocol.Buffer) {
		b.PutPosition(fb.StartX, fb.StartY, fb.StartZ)
	})
	it.custom.addFields(&m)
	return m
}

func fallingSpawnPayload(it *fallingEntity) []byte {
	return spawnEntityPayload(spawnEntity{
		id: it.fb.ID, uuid: it.uuid, typ: protocol.EntityTypeFallingBlock,
		x: it.fb.X, y: it.fb.Y, z: it.fb.Z,
		vx: it.fb.VX, vy: it.fb.VY, vz: it.fb.VZ,
		data: int32(it.fb.BlockState),
	})
}

func (s *Server) spawnFallingDrop(w *world.World, ev entity.FallingEvent) {
	if int(ev.State) >= registry.StateCount {
		return
	}
	item, ok := registry.BlockOf(ev.State).Item()
	if !ok {
		return
	}
	it := s.newItemEntity(w, protocol.ItemStack{ItemID: int32(item), Count: 1},
		ev.FeetX, ev.FeetY, ev.FeetZ,
		s.popRng.Float64()*0.2-0.1, 0.2, s.popRng.Float64()*0.2-0.1,
		entity.BreakPickupDelay)
	// Separate falling-block and item passes need skipStep to match vanilla's single entity pass.
	it.skipStep = true
	s.registerFreshItem(it)
}

func (s *Server) playFallingBroken(w *world.World, ev entity.FallingEvent) {
	if int(ev.State) >= registry.StateCount {
		return
	}
	event, ok := registry.BlockOf(ev.State).FallingBrokenEvent()
	if !ok {
		return
	}
	if event == protocol.WorldEventBlockBreak {
		centerY := ev.FeetY + entity.FallingHeight/2
		s.broadcastLevelEvent(w, event,
			int32(math.Floor(ev.FeetX)), int32(math.Floor(centerY)),
			int32(math.Floor(ev.FeetZ)), int32(ev.State))
		s.gameEvent(w, rules.GameEventBlockDestroy, ev.FeetX, centerY, ev.FeetZ, rules.GameEventContext{})
		return
	}
	s.broadcastLevelEvent(w, event, ev.X, ev.Y, ev.Z, 0)
}

func (s *Server) killFallingBlock(it *fallingEntity) {
	s.fallingMu.Lock()
	it.fb.Dead = true
	s.fallingHasDead = true
	s.fallingMu.Unlock()
	s.entityDestroyed(it.uuid)
	s.broadcastWorld(it.w, protocol.IDPlayRemoveEntities,
		removeEntitiesPayload([]int32{it.fb.ID}))
}

func (s *Server) teleportFallingBlock(it *fallingEntity, to player.Position, by string) {
	fallingTracker.teleport(s, it, func() {
		it.fb.SetPos(to.X, to.Y, to.Z)
		it.fb.VX, it.fb.VY, it.fb.VZ = 0, 0, 0
		it.look.yaw, it.look.pitch = to.Yaw, to.Pitch
	})
	logTeleported("falling block", to, by)
}

// Hold the falling-block lock while saving a registered body.
func (s *Server) fallingTwinAt(it *fallingEntity, to *dimension, pos player.Position) *fallingEntity {
	twin := fallingOfTag(s, to.w, fallingTag(it).Entries())
	if twin == nil {
		return nil
	}
	twin.fb.SetPos(pos.X, pos.Y, pos.Z)
	return twin
}

func (s *Server) finishFallingTravel(it *fallingEntity, kind rules.PortalKind) {
	pos := player.Position{X: it.fb.X, Y: it.fb.Y, Z: it.fb.Z}
	s.crossPortal(it.w, it.fb.ID, pos, kind, func(to *dimension, spot world.SpawnPos, _ [2]int32) func() {
		twin := s.fallingTwinAt(it, to, standingAt(spot))
		if twin == nil {
			slog.Error("could not carry a falling block across a portal")
			return nil
		}
		return func() {
			s.registerFalling(twin)
			slog.Debug("falling block travelled through a portal",
				"to", to.name, "x", twin.fb.X, "y", twin.fb.Y, "z", twin.fb.Z)
		}
	}, func() {
		s.fallingMu.Lock()
		s.fallings = append(s.fallings, it)
		fallingTracker.file(s, it)
		s.fallingMu.Unlock()
	})
}
