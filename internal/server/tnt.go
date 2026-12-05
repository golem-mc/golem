package server

import (
	"log/slog"
	"math"
	"math/rand"
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type tntEntity struct {
	bodySeat
	tnt  *entity.TNT
	w    *world.World
	uuid uuid.UUID
	rand *rand.Rand

	bodyTrack[int]

	ownerUUID uuid.UUID

	portal rules.EntityPortal

	usedPortal bool

	tags nbt.StringSet

	custom customName
	look   entityLook
}

var tntTracker = trackedKind[*tntEntity, int]{
	trackWorldChunks: true,

	admitsType:       func(typ string) bool { return typ == tntEntityID },
	invalidatePiston: func(dim *dimension) { dim.pistons.tnts.built = false },
	pistonBit:        pistonTNTs,

	rangeChunks: registry.EntityTypeTnt.Size().TrackingRange,
	interval:    registry.EntityTypeTnt.Size().UpdateInterval,
	lock:        func(s *Server) *sync.Mutex { return &s.tntMu },
	list:        func(s *Server) *[]*tntEntity { return &s.tnts },
	chunks:      func(s *Server) *entity.ChunkIndex[*tntEntity] { return &s.tntChunks },
	filing:      func(it *tntEntity) *entity.Filing { return &it.tnt.Filing },
	uuid:        func(it *tntEntity) uuid.UUID { return it.uuid },
	track:       func(it *tntEntity) *bodyTrack[int] { return &it.bodyTrack },
	world:       func(it *tntEntity) *world.World { return it.w },
	id:          func(it *tntEntity) int32 { return it.tnt.ID },
	dead:        func(it *tntEntity) bool { return it.tnt.Dead },
	crossed: func(s *Server, it *tntEntity, at player.Position) {
		it.tnt.VX, it.tnt.VY, it.tnt.VZ = 0, 0, 0
		it.tnt.OwnerID = s.resolveOwner(it.ownerUUID)
	},
	pose: func(it *tntEntity) bodyPose {
		return bodyPose{x: it.tnt.X, y: it.tnt.Y, z: it.tnt.Z, onGround: it.tnt.OnGround}
	},
	pairing: tntPairing,
	seat:    (*tntEntity).riderSeat,
	own:     func(it *tntEntity) int { return it.tnt.Fuse },
}

func (s *Server) tickTNT() {
	s.lockTick(&s.tntMu)
	none := len(s.tnts) == 0
	s.unlockTick(&s.tntMu)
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

	var (
		out            trackSends
		motions, metas sendList
		removals       = make(map[*world.World][]int32)
		blasts         []blast
		ores           []cellSpot
		slides         []honeySlide
		bounces        []bodyBounce
		bodyLandings   []bodyLanding
		groundSteps    []groundStep
	)

	colliders := s.collidersByWorld(tntCollisions, moversOf(s, &s.tntMu, &s.tnts, func(it *tntEntity) (*world.World, float64, float64) { return it.w, it.tnt.X, it.tnt.Z }))
	gate := s.newEntityGate()
	var held []*tntEntity
	defer func() { tntTracker.dormantPass(s, held) }()
	s.lockTick(&s.tntMu)
	type tntPortalTravel struct {
		it   *tntEntity
		kind rules.PortalKind
	}
	var travels []tntPortalTravel
	var gates []gatewayTouch
	limit := s.Config.MaxTNTPerTick
	var portalTicked, ticked map[*world.World]int
	if limit > 0 {
		portalTicked = make(map[*world.World]int)
		ticked = make(map[*world.World]int)
	}
	portalAlive := s.tnts[:0]
	for _, it := range s.tnts {
		if it.tnt.Dead {
			tntTracker.unfile(it)
			continue
		}
		if limit > 0 {
			if portalTicked[it.w] >= limit || !gate.ticks(it.w, it.tnt.X, it.tnt.Z) {
				portalAlive = append(portalAlive, it)
				continue
			}
			portalTicked[it.w]++
		}
		if it.riding() {
			portalAlive = append(portalAlive, it)
			continue
		}
		state, kind, due := gate.stepPortal(it.w, it.tnt.X, it.tnt.Y, it.tnt.Z, &it.portal, portalCooldownTicks)
		s.notePortalTouch(nil, it.uuid, it.w, it.tnt.X, it.tnt.Y, it.tnt.Z, state)
		if !due {
			if state == rules.EndGatewayState {
				gatewayTouchAt(&gates, it.w, it.tnt.X, it.tnt.Y, it.tnt.Z, gatewayTouch{
					mu: &s.tntMu, portal: &it.portal, cooldown: portalCooldownTicks,
					move: func(to player.Position) { s.gatewayMoveTNT(it, to) },
				})
			}
			portalAlive = append(portalAlive, it)
			continue
		}
		if limit > 0 {
			ticked[it.w]++
		}
		tntTracker.unfile(it)
		travels = append(travels, tntPortalTravel{it: it, kind: kind})
	}
	s.tnts = portalAlive

	alive := s.tnts[:0]
	for _, it := range s.tnts {
		if it.tnt.Dead {
			tntTracker.unfile(it)
			continue // the fuse ran out before this tick
		}
		if limit > 0 && ticked[it.w] >= limit {
			alive = append(alive, it)
			continue
		}
		if !gate.ticks(it.w, it.tnt.X, it.tnt.Z) {
			held = append(held, it)
			alive = append(alive, it)
			continue
		}
		if limit > 0 {
			ticked[it.w]++
		}
		var events []entity.TNTEvent
		if it.riding() {
			events = it.tnt.RideTick()
		} else {
			events = it.tnt.Step(colliders[it.w])
		}
		if it.tnt.LandedFall > 0 {
			it.tnt.LandedFall = 0
			bodyLandings = append(bodyLandings, bodyLanding{w: it.w, x: it.tnt.X, y: it.tnt.Y, z: it.tnt.Z, halfWidth: entity.TNTHalfWidth})
		}
		for _, ev := range events {
			switch ev.Kind {
			case entity.TntSteppedOnRedstoneOre:
				ores = append(ores, cellSpot{it.w, int32(ev.X), int32(ev.Y), int32(ev.Z)})
			case entity.TntSlid:
				slides = append(slides, honeySlide{it.w, it.tnt.ID, it.tnt.X, it.tnt.Y, it.tnt.Z})
			}
		}
		if it.tnt.OnGround {
			if st, ok := groundStepOf(it.w, it.tnt.X, it.tnt.Y, it.tnt.Z, entity.TNTHalfWidth, false); ok {
				groundSteps = append(groundSteps, st)
			}
		}
		if it.tnt.TakeBounce() {
			bounces = append(bounces, bodyBounce{w: it.w, source: it.uuid, x: it.tnt.X, y: it.tnt.Y, z: it.tnt.Z, halfWidth: entity.TNTHalfWidth, quiet: true})
		}
		if it.tnt.Dead {
			for _, ev := range events {
				blasts = s.tntBlast(it, ev, blasts)
			}
			removals[it.w] = append(removals[it.w], it.tnt.ID)
			s.entityDestroyed(it.uuid)
			tntTracker.unfile(it)
			continue
		}

		body := tntTracker.body(it)
		mt := body.schedule(false)

		var motion *outbound
		if it.motionDue(it.tnt.VX, it.tnt.VY, it.tnt.VZ, false) {
			motion = &outbound{id: protocol.IDPlaySetEntityMotion,
				data: entityVelocityPayload(it.tnt.ID, it.tnt.VX, it.tnt.VY, it.tnt.VZ)}
		}

		frozen := it.frozenDelta(it.tnt.ID, it.tnt.TicksFrozen)
		still, prevTick := body.stillSince(tick)
		for _, i := range body.watchers(near[it.w]) {
			wh := watchers[it.w][i]
			c := wh.c
			if c.theWorld() != it.w {
				continue // crossed to another dimension since the snapshot
			}
			was, seen := body.settleOrTold(wh, still, prevTick, &out)
			if !seen {
				continue
			}
			if motion != nil {
				motions.add(c, *motion)
			}
			if was.own != it.tnt.Fuse {
				was.own = it.tnt.Fuse
				metas.add(c, outbound{id: protocol.IDPlayEntityMetadata, data: tntFusePayload(it)})
			}
			if frozen != nil {
				metas.add(c, outbound{id: protocol.IDPlayEntityMetadata, data: frozen})
			}
			if mt.gate {
				body.moveTold(was, c, mt, &out)
			}
		}

		for _, ev := range events {
			blasts = s.tntBlast(it, ev, blasts)
		}
		if it.tnt.Dead {
			tntTracker.unfile(it)
		} else {
			alive = append(alive, it)
		}
	}
	s.tnts = alive
	if len(blasts) > 1 {
		s.tntBlasts.build(s.tnts)
	}
	s.unlockTick(&s.tntMu)

	for w, ids := range removals {
		s.broadcastWorld(w, protocol.IDPlayRemoveEntities, removeEntitiesPayload(ids))
	}

	s.runBodyBounces(bounces)
	s.runBodyLandings(bodyLandings)
	s.runGroundSteps(groundSteps)
	applyEach(s, slides, (*Server).slideHoney)

	for _, o := range ores {
		s.lightRedstoneOre(o.w, o.x, o.y, o.z)
	}
	for _, b := range blasts {
		s.runExplosion(b)
	}
	s.lockTick(&s.tntMu)
	s.tntBlasts.drop()
	s.unlockTick(&s.tntMu)

	out.send()
	motions.send()
	metas.send()

	s.touchGateways(gates)
	for _, tr := range travels {
		s.finishTNTTravel(tr.it, tr.kind)
	}
}

func (s *Server) tntBlast(it *tntEntity, ev entity.TNTEvent, blasts []blast) []blast {
	switch ev.Kind {
	case entity.TntExploded:
		if !it.w.TNTExplodes() {
			return blasts
		}
		ownerID, ownerName := s.tntOwnerName(it)
		killer := s.entityKiller(it.w, ownerID)
		damageType := rules.DamageTypePlayerExplosion
		if ownerID == 0 {
			damageType = rules.DamageTypeExplosion
		}
		var spared func(int32, int32, int32) bool
		var blockResist func(int32, int32, int32) (float64, bool)
		if it.usedPortal {
			spared, blockResist = portalSparing(it.w)
		}
		return append(blasts, blast{
			blockResist: blockResist, spared: spared,
			w: it.w,
			x: ev.X, y: ev.Y, z: ev.Z,
			radius:      ev.Radius,
			causeID:     ownerID,
			causeName:   ownerName,
			causeKiller: killer,
			causeUUID:   it.ownerUUID,
			directID:    it.tnt.ID,
			directUUID:  it.uuid,
			directName:  s.directNameOf(killer, protocol.EntityTypeTnt, it.uuid, it.custom),
			silent:      it.tnt.Silent,
			directType:  "minecraft:tnt",
			directLoot:  &rules.LootEntity{Type: "minecraft:tnt", Tags: it.tags.Values()},
			directInWater: rules.IsWater(it.w.BlockAt(
				int32(math.Floor(it.tnt.X)), int32(math.Floor(it.tnt.Y)), int32(math.Floor(it.tnt.Z)))),
			damageType: damageType,
			rng:        it.rand,

			interaction: rules.TNTExplosionInteraction(s.world),
		})
	}
	return blasts
}

func (s *Server) tntOwnerName(it *tntEntity) (int32, string) {
	return s.ownerNameOf(it.w, it.tnt.OwnerID)
}

func (s *Server) ownerNameOf(w *world.World, owner int32) (int32, string) {
	if owner == 0 {
		return 0, ""
	}
	if c := s.entityClient(owner); c != nil {
		return owner, c.player.Name
	}
	if name, ok := s.mobNameByID(w, owner); ok {
		return owner, name
	}
	return 0, ""
}

func (s *Server) spawnTNT(w *world.World, x, y, z float64, fuse int, ownerID int32, ownerName string, ownerUUID uuid.UUID, nudge bool) *tntEntity {
	it := s.newTNTEntity(w, x, y, z, fuse, ownerID, ownerUUID, nudge)
	if it == nil {
		return nil
	}
	slog.Debug("primed tnt lit", "fuse", fuse, "by", ownerName)
	s.registerTNT(it)
	return it
}

func (s *Server) newTNTEntity(w *world.World, x, y, z float64, fuse int, ownerID int32, ownerUUID uuid.UUID, nudge bool) *tntEntity {
	state := registry.BlockTnt.DefaultState()
	id := s.nextEntity()
	seed := s.entitySeed(id)
	dice := entity.NewDice(seed)
	var vx, vy, vz float64
	if nudge {
		vx, vy, vz = entity.TNTNudgeVelocity(dice)
		dice.Seed(seed)
	}
	return &tntEntity{
		tnt: entity.NewTNT(id, x, y, z, vx, vy, vz,
			fuse, state, ownerID),
		uuid:      uuid.New(),
		w:         w,
		rand:      dice,
		ownerUUID: ownerUUID,
	}
}

func (s *Server) registerTNT(it *tntEntity) { tntTracker.register(s, it) }

func tntPairing(it *tntEntity) []outbound {
	return it.seatPairing(spawnAndMetadata(tntSpawnPayload(it), tntMetadataPayload(it)))
}

type tntMetadataState struct {
	flags             uint8
	silent, noGravity bool
	fuse              int
	frozen            int
	blockState        uint16
	custom            customName
}

func tntMetadataStateOf(it *tntEntity) tntMetadataState {
	t := it.tnt
	return tntMetadataState{it.look.glowFlags(), t.Silent, t.NoGravity, t.Fuse, t.TicksFrozen, t.BlockState, it.custom}
}

func tntMetadataPayload(it *tntEntity) []byte {
	defaults := tntMetadataState{fuse: entity.TNTDefaultFuse, blockState: registry.BlockTnt.DefaultState()}
	now := tntMetadataStateOf(it)
	return tntMetadataTable(it.tnt.ID, &now, &defaults, false)
}

func tntMetadataTable(id int32, now, was *tntMetadataState, fuseOnly bool) []byte {
	if !fuseOnly && *now == *was {
		return nil
	}
	var b protocol.Buffer
	b.PutVarInt(id)
	if !fuseOnly && now.flags != was.flags {
		b.PutMetadata(protocol.MetadataIndexEntityFlags, protocol.MetadataByte)
		b.PutU8(now.flags)
	}
	if !fuseOnly && now.silent != was.silent {
		b.PutMetadata(protocol.MetadataIndexSilent, protocol.MetadataBoolean)
		b.PutBool(now.silent)
	}
	if !fuseOnly && now.noGravity != was.noGravity {
		b.PutMetadata(protocol.MetadataIndexNoGravity, protocol.MetadataBoolean)
		b.PutBool(now.noGravity)
	}
	if !fuseOnly && now.frozen != was.frozen {
		b.PutMetadata(protocol.MetadataIndexTicksFrozen, protocol.MetadataVarInt)
		b.PutVarInt(int32(now.frozen))
	}
	if fuseOnly || now.fuse != was.fuse {
		b.PutMetadata(protocol.MetadataIndexTNTFuse, protocol.MetadataVarInt)
		b.PutVarInt(int32(now.fuse))
	}
	if !fuseOnly && now.blockState != was.blockState {
		b.PutMetadata(protocol.MetadataIndexTNTBlockState, protocol.MetadataBlockState)
		b.PutVarInt(int32(now.blockState))
	}
	if !fuseOnly {
		now.custom.putMetadata(&b, was.custom)
	}
	b.EndMetadata()
	return b.Bytes()
}

func tntFusePayload(it *tntEntity) []byte {
	now := tntMetadataState{fuse: it.tnt.Fuse}
	return tntMetadataTable(it.tnt.ID, &now, nil, true)
}

func tntSpawnPayload(it *tntEntity) []byte {
	return spawnEntityPayload(spawnEntity{
		id: it.tnt.ID, uuid: it.uuid, typ: protocol.EntityTypeTnt,
		x: it.tnt.X, y: it.tnt.Y, z: it.tnt.Z,
		vx: it.tnt.VX, vy: it.tnt.VY, vz: it.tnt.VZ,
	})
}

func (s *Server) killTNT(it *tntEntity) {
	s.tntMu.Lock()
	it.tnt.Dead = true
	s.tntHasDead = true
	s.tntMu.Unlock()
	s.entityDestroyed(it.uuid)
	s.broadcastWorld(it.w, protocol.IDPlayRemoveEntities,
		removeEntitiesPayload([]int32{it.tnt.ID}))
}

func (s *Server) teleportTNT(it *tntEntity, to player.Position, by string) {
	tntTracker.teleport(s, it, func() {
		it.look.yaw, it.look.pitch = to.Yaw, to.Pitch
		it.tnt.SetPos(to.X, to.Y, to.Z)
		it.tnt.VX, it.tnt.VY, it.tnt.VZ = 0, 0, 0
		it.usedPortal = true
	})
	logTeleported("primed tnt", to, by)
}

func (s *Server) tntTwinAt(it *tntEntity, to *dimension, pos player.Position) *tntEntity {
	twin := tntOfTag(s, to.w, tntTag(it).Entries())
	if twin == nil {
		return nil
	}
	twin.tnt.SetPos(pos.X, pos.Y, pos.Z)
	twin.usedPortal = true
	return twin
}

func (s *Server) finishTNTTravel(it *tntEntity, kind rules.PortalKind) {
	pos := player.Position{X: it.tnt.X, Y: it.tnt.Y, Z: it.tnt.Z}
	s.crossPortal(it.w, it.tnt.ID, pos, kind, func(to *dimension, spot world.SpawnPos, _ [2]int32) func() {
		twin := s.tntTwinAt(it, to, standingAt(spot))
		if twin == nil {
			slog.Error("could not carry a primed tnt across a portal")
			return nil
		}
		return func() {
			twin.tnt.OwnerID = s.resolveOwner(twin.ownerUUID)
			s.registerTNT(twin)
			slog.Debug("primed tnt travelled through a portal",
				"to", to.name, "x", twin.tnt.X, "y", twin.tnt.Y, "z", twin.tnt.Z)
		}
	}, func() {
		s.tntMu.Lock()
		s.tnts = append(s.tnts, it)
		tntTracker.file(s, it)
		s.tntMu.Unlock()
	})
}

func soundEffectHolderAt(sound protocol.SoundHolder, category int32, x, y, z float64, volume, pitch float32) []byte {
	var b protocol.Buffer
	protocol.PutSoundHolder(&b, sound)
	return soundEffectTail(&b, category, x, y, z, volume, pitch)
}

func putSound(b *protocol.Buffer, sound registry.Sound) {
	if sound.IsPack() {
		protocol.PutSoundHolder(b, sound.Holder())
		return
	}
	b.PutVarInt(int32(sound))
}

func soundEffectIDAt(sound registry.Sound, category int32, x, y, z float64, volume, pitch float32) []byte {
	var b protocol.Buffer
	putSound(&b, sound)
	return soundEffectTail(&b, category, x, y, z, volume, pitch)
}

func soundEffectTail(b *protocol.Buffer, category int32, x, y, z float64, volume, pitch float32) []byte {
	b.PutVarInt(category)
	b.PutI32(int32(x * 8))
	b.PutI32(int32(y * 8))
	b.PutI32(int32(z * 8))
	b.PutF32(volume)
	b.PutF32(pitch)
	putSoundSeed(b)
	return b.Bytes()
}

func entitySoundEffectID(sound registry.Sound, category, entityID int32, volume, pitch float32) []byte {
	var b protocol.Buffer
	putSound(&b, sound)
	return entitySoundEffectTail(&b, category, entityID, volume, pitch)
}

func entitySoundEffectTail(b *protocol.Buffer, category, entityID int32, volume, pitch float32) []byte {
	b.PutVarInt(category)
	b.PutVarInt(entityID)
	b.PutF32(volume)
	b.PutF32(pitch)
	putSoundSeed(b)
	return b.Bytes()
}

func playSoundEffect(name string, category int32, x, y, z float64, volume, pitch float32, seed int64) []byte {
	var b protocol.Buffer
	b.PutVarInt(0) // inline sound event, not a registry ID
	b.PutString(name)
	b.PutBool(false) // no fixed range
	b.PutVarInt(category)
	b.PutI32(int32(x * 8))
	b.PutI32(int32(y * 8))
	b.PutI32(int32(z * 8))
	b.PutF32(volume)
	b.PutF32(pitch)
	b.PutI64(seed)
	return b.Bytes()
}

type tntBlastIndex struct {
	grid   entity.BoxGrid
	bodies []*tntEntity
	ys     []float64 // Y of bodies[i]
	hits   []int32
	out    []*tntEntity
	active bool
}

func (x *tntBlastIndex) build(list []*tntEntity) {
	x.grid.Cell = 8
	x.grid.Reset()
	clear(x.bodies)
	x.bodies = x.bodies[:0]
	x.ys = x.ys[:0]
	if len(list) > 0 {
		minX, maxX := list[0].tnt.X, list[0].tnt.X
		minZ, maxZ := list[0].tnt.Z, list[0].tnt.Z
		for _, it := range list[1:] {
			minX, maxX = min(minX, it.tnt.X), max(maxX, it.tnt.X)
			minZ, maxZ = min(minZ, it.tnt.Z), max(maxZ, it.tnt.Z)
		}
		x.grid.SetPointBounds(minX, maxX, minZ, maxZ, len(list))
		x.bodies = append(x.bodies, list...)
		for i, it := range list {
			x.grid.AddPoint(int32(i), it.tnt.X, it.tnt.Z)
			x.ys = append(x.ys, it.tnt.Y)
		}
	}
	x.active = true
}

func (x *tntBlastIndex) drop() {
	x.active = false
	x.grid.Reset()
	clear(x.bodies)
	x.bodies = x.bodies[:0]
	x.ys = x.ys[:0]
	clear(x.out)
	x.out = x.out[:0]
}

func (x *tntBlastIndex) near(list []*tntEntity, cx, cy, cz, radius float64) []*tntEntity {
	n := len(x.bodies)
	if !x.active || n == 0 || len(list) < n || list[n-1] != x.bodies[n-1] || list[0] != x.bodies[0] {
		return list
	}
	x.hits = x.hits[:0]
	x.grid.QueryPoints(entity.NewAABB(cx-radius, cy-radius, cz-radius, cx+radius, cy+radius, cz+radius),
		func(i int32) {
			if y := x.ys[i]; y >= cy-radius && y <= cy+radius {
				x.hits = append(x.hits, i)
			}
		})
	slices.Sort(x.hits)
	clear(x.out)
	x.out = x.out[:0]
	for _, i := range x.hits {
		x.out = append(x.out, x.bodies[i])
	}
	x.out = append(x.out, list[n:]...)
	return x.out
}
