package server

import (
	"log/slog"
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

type orbEntity struct {
	bodySeat
	orb  *entity.Orb
	w    *world.World
	uuid uuid.UUID

	bodyTrack[struct{}]

	portal rules.EntityPortal

	tags nbt.StringSet

	custom customName
	look   entityLook
}

var orbTracker = trackedKind[*orbEntity, struct{}]{
	trackWorldChunks: true,

	admitsType:       func(typ string) bool { return typ == orbEntityID },
	invalidatePiston: func(dim *dimension) { dim.pistons.orbs.built = false },
	pistonBit:        pistonOrbs,

	rangeChunks: registry.EntityTypeExperienceOrb.Size().TrackingRange,
	interval:    registry.EntityTypeExperienceOrb.Size().UpdateInterval,
	lock:        func(s *Server) *sync.Mutex { return &s.orbsMu },
	list:        func(s *Server) *[]*orbEntity { return &s.orbs },
	chunks:      func(s *Server) *entity.ChunkIndex[*orbEntity] { return &s.orbChunks },
	filing:      func(it *orbEntity) *entity.Filing { return &it.orb.Filing },
	uuid:        func(it *orbEntity) uuid.UUID { return it.uuid },
	track:       func(it *orbEntity) *bodyTrack[struct{}] { return &it.bodyTrack },
	world:       func(it *orbEntity) *world.World { return it.w },
	id:          func(it *orbEntity) int32 { return it.orb.ID },
	dead:        func(it *orbEntity) bool { return it.orb.Dead },
	crossed:     func(_ *Server, it *orbEntity, _ player.Position) { it.orb.VX, it.orb.VY, it.orb.VZ = 0, 0, 0 },
	pose:        func(it *orbEntity) bodyPose { return bodyPose{x: it.orb.X, y: it.orb.Y, z: it.orb.Z} },
	pairing:     orbPairing,
	seat:        (*orbEntity).riderSeat,
}

type orbWatcher struct {
	c    *client
	view entity.OrbPlayer
}

func orbWatchers(clients []*client) map[*world.World][]orbWatcher {
	watchers := make(map[*world.World][]orbWatcher)
	for _, c := range clients {
		if c.player == nil {
			continue
		}
		pos := c.player.Position()
		vitals := c.player.Vitals()
		spectator := vitals.GameMode == protocol.GameModeSpectator
		w := c.theWorld()
		watchers[w] = append(watchers[w], orbWatcher{
			c: c,
			view: entity.OrbPlayer{
				X: pos.X, Y: pos.Y, Z: pos.Z,
				EntityID:  c.player.EntityID,
				Spectator: spectator,
				Dead:      vitals.Dead,
				Reach:     c.pickupBox(),
				EyeHeight: c.dims(c.player.Appearance().Pose).EyeHeight,
				TakeReady: !spectator && !vitals.Dead && c.takeXpDelay.Load() == 0,
			},
		})
	}
	return watchers
}

func refuseFurtherTakes(views []entity.OrbPlayer, collector int32) {
	for i := range views {
		if views[i].EntityID == collector {
			views[i].TakeReady = false
		}
	}
}

func orbViews(watchers map[*world.World][]orbWatcher) map[*world.World][]entity.OrbPlayer {
	views := make(map[*world.World][]entity.OrbPlayer, len(watchers))
	for w, ws := range watchers {
		for _, watcher := range ws {
			views[w] = append(views[w], watcher.view)
		}
	}
	return views
}

func (s *Server) tickOrbs() {
	s.lockTick(&s.orbsMu)
	none := len(s.orbs) == 0
	s.unlockTick(&s.orbsMu)
	if none {
		return
	}
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()

	watchers := orbWatchers(clients)
	near := nearbyWorlds(watchers, func(w orbWatcher) trackingWatcher {
		return trackingWatcher{c: w.c, x: w.view.X, z: w.view.Z, chunkRadius: w.c.chunkRadius()}
	})
	defer releaseNearbyWorlds(near)

	type orbSound struct {
		w *world.World
		outbound
	}

	var (
		out       trackSends
		sounds    []orbSound
		flakes    []snowflakeSpot
		ores      []cellSpot
		cauldrons []cellSpot
		snows     []cellSpot

		removals = make(map[*world.World][]int32)
		takes    []orbTake

		stepped []*orbEntity

		announced    = make(map[*orbEntity]bool)
		splashes     []projectileSplash
		bodyLandings []bodyLanding
	)

	colliders := s.collidersByWorld(orbCollisions, moversOf(s, &s.orbsMu, &s.orbs, func(it *orbEntity) (*world.World, float64, float64) { return it.w, it.orb.X, it.orb.Z }))
	gate := s.newEntityGate()
	var held []*orbEntity
	defer func() { orbTracker.dormantPass(s, held) }()
	s.lockTick(&s.orbsMu)
	type orbPortalTravel struct {
		it   *orbEntity
		kind rules.PortalKind
	}
	var travels []orbPortalTravel
	var gates []gatewayTouch
	portalAlive := s.orbs[:0]
	for _, it := range s.orbs {
		if it.orb.Dead {
			orbTracker.unfile(it)
			continue
		}
		if it.riding() {
			portalAlive = append(portalAlive, it)
			continue
		}
		state, kind, due := gate.stepPortal(it.w, it.orb.X, it.orb.Y, it.orb.Z, &it.portal, portalCooldownTicks)
		s.notePortalTouch(nil, it.uuid, it.w, it.orb.X, it.orb.Y, it.orb.Z, state)
		if !due {
			if state == rules.EndGatewayState {
				gatewayTouchAt(&gates, it.w, it.orb.X, it.orb.Y, it.orb.Z, gatewayTouch{
					mu: &s.orbsMu, portal: &it.portal, cooldown: portalCooldownTicks,
					move: func(to player.Position) { s.gatewayMoveOrb(it, to) },
				})
			}
			portalAlive = append(portalAlive, it)
			continue
		}
		orbTracker.unfile(it)
		travels = append(travels, orbPortalTravel{it: it, kind: kind})
	}
	s.orbs = portalAlive

	live := make([]*orbEntity, 0, len(s.orbs))
	slot := make([]int, 0, len(s.orbs))
	orbsIn := make(map[*world.World]*bodyNear[*entity.Orb])
	for _, it := range s.orbs {
		if it.orb.Dead {
			continue
		}
		n := orbsIn[it.w]
		if n == nil {
			n = newBodyNear(entity.OrbMergeReach, func(o *entity.Orb) (float64, float64) { return o.X, o.Z })
			orbsIn[it.w] = n
		}
		live = append(live, it)
		slot = append(slot, n.add(it.orb))
	}
	defer func() {
		for _, n := range orbsIn {
			n.release()
		}
	}()
	views := orbViews(watchers)
	alive := s.orbs[:0]
	for k, it := range live {
		if !gate.ticks(it.w, it.orb.X, it.orb.Z) {
			held = append(held, it)
			alive = append(alive, it)
			continue
		}
		players, neighbours := views[it.w], orbsIn[it.w]

		var events []entity.OrbEvent
		if it.riding() {
			events = it.orb.RideTick(colliders[it.w], players)
		} else {
			events = it.orb.Step(colliders[it.w], players, neighbours.query)
		}
		if it.orb.LandedFall > 0 {
			it.orb.LandedFall = 0
			bodyLandings = append(bodyLandings, bodyLanding{w: it.w, x: it.orb.X, y: it.orb.Y, z: it.orb.Z, halfWidth: entity.OrbHalfSize})
		}
		if sp := it.orb.Splash; sp != nil {
			splashes = append(splashes, projectileSplash{w: it.w, x: sp.X, y: sp.Y, z: sp.Z, volume: sp.Volume, pitch: sp.Pitch})
		}
		neighbours.moved(slot[k])
		stepped = append(stepped, it)
		body := orbTracker.body(it)
		mt := body.schedule(it.orb.TakeSync())
		var motion []byte
		if mt.gate && !mt.rotationOnly && it.motionDue(it.orb.VX, it.orb.VY, it.orb.VZ, true) {
			motion = entityVelocityPayload(it.orb.ID, it.orb.VX, it.orb.VY, it.orb.VZ)
		}
		frozen := it.frozenDelta(it.orb.ID, it.orb.TicksFrozen)
		for _, i := range body.watchers(near[it.w]) {
			w := watchers[it.w][i]
			if w.c.theWorld() != it.w {
				continue // crossed to another dimension since the snapshot
			}
			paired := len(out.showTos)
			was, seen := body.settle(w.c, w.view.X, w.view.Z, w.c.chunkRadius(), &out)
			if seen && frozen != nil {
				out.moves.add(w.c, outbound{id: protocol.IDPlayEntityMetadata, data: frozen})
			}
			if !seen || !mt.gate {
				continue
			}
			if motion != nil && len(out.showTos) == paired { // not paired by this settle
				out.moves.add(w.c, outbound{id: protocol.IDPlaySetEntityMotion, data: motion})
			}
			body.moveTold(was, w.c, mt, &out)
		}

		for _, ev := range events {
			switch ev.Kind {
			case entity.OrbTaken:
				takes = append(takes, orbTake{orb: it, collector: ev.Collector, value: it.orb.Value})
				refuseFurtherTakes(views[it.w], ev.Collector)
				if it.orb.Dead {
					announced[it] = true
				}
			case entity.OrbMerged:
				s.orbHasDead = true
			case entity.OrbExpired:
				removals[it.w] = append(removals[it.w], it.orb.ID)
				s.entityDestroyed(it.uuid)
				announced[it] = true
			case entity.OrbBurned:
				sounds = append(sounds, orbSound{w: it.w, id: protocol.IDPlaySoundEffect,
					data: s.burnSound(protocol.SoundCategoryAmbient, it.orb.X, it.orb.Y, it.orb.Z)})
			case entity.OrbExtinguished:
				sounds = append(sounds, orbSound{w: it.w, id: protocol.IDPlaySoundEffect,
					data: s.extinguishSound(protocol.SoundCategoryAmbient, it.orb.X, it.orb.Y, it.orb.Z)})
			case entity.OrbDousedCauldron:
				cauldrons = append(cauldrons, cellSpot{it.w, ev.X, ev.Y, ev.Z})
			case entity.OrbMeltedSnow:
				snows = append(snows, cellSpot{it.w, ev.X, ev.Y, ev.Z})
			case entity.OrbSteppedOnRedstoneOre:
				ores = append(ores, cellSpot{it.w, ev.X, ev.Y, ev.Z})
			case entity.OrbSnowflake:
				flakes = append(flakes, snowflakeSpot{it.w, it.orb.X, float64(ev.Y + 1), it.orb.Z})
			}
		}
		if it.orb.Dead {
			orbTracker.unfile(it)
		} else {
			alive = append(alive, it)
		}
	}
	for _, it := range stepped {
		if it.orb.Dead && !announced[it] {
			removals[it.w] = append(removals[it.w], it.orb.ID)
			s.entityDestroyed(it.uuid)
		}
	}
	s.orbs = alive
	s.unlockTick(&s.orbsMu)
	s.runBodyLandings(bodyLandings)

	out.send()
	applyEach(s, splashes, (*Server).splashProjectile)
	for w, ids := range removals {
		s.broadcastWorld(w, protocol.IDPlayRemoveEntities, removeEntitiesPayload(ids))
	}
	for _, sound := range sounds {
		s.broadcastWorld(sound.w, sound.id, sound.data)
	}
	applyEach(s, cauldrons, (*Server).douseCellCauldron)
	applyEach(s, snows, (*Server).meltCellSnow)
	for _, o := range ores {
		s.lightRedstoneOre(o.w, o.x, o.y, o.z)
	}
	s.rollSnowflakes(flakes)
	for _, take := range takes {
		s.orbTaken(take)
	}

	s.touchGateways(gates)
	for _, tr := range travels {
		s.finishOrbTravel(tr.it, tr.kind)
	}
}

func (s *Server) tickOrbPickups() {
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()

	views := orbViews(orbWatchers(clients))

	var takes []orbTake
	s.lockTick(&s.orbsMu)
	for _, it := range s.orbs {
		if it.orb.Dead {
			continue
		}
		for _, ev := range it.orb.PlayerTouch(views[it.w]) {
			s.orbHasDead = s.orbHasDead || it.orb.Dead
			if ev.Kind == entity.OrbTaken {
				takes = append(takes, orbTake{orb: it, collector: ev.Collector, value: it.orb.Value})
				refuseFurtherTakes(views[it.w], ev.Collector)
			}
		}
	}
	s.unlockTick(&s.orbsMu)
	for _, take := range takes {
		s.orbTaken(take)
	}
}

type orbTake struct {
	orb       *orbEntity
	collector int32
	value     int
}

func (s *Server) orbTaken(take orbTake) {
	c := s.entityClient(take.collector)
	if c == nil {
		return
	}
	c.takeXpDelay.Store(2)

	var mended []slotWear
	worth := take.value
	if worth > 0 {
		c.player.Inventory(func(inv *player.Inventory) {
			// equipment and windowSlots must use the same slot order.
			equipment := inv.Equipment()
			windowSlots := inv.EquipmentWindowSlots()
			pieces := make([]rules.EnchPiece, len(equipment))
			for i := range equipment {
				pieces[i] = rules.EnchPiece{Stack: equipment[i], Slot: player.EquipmentSlots[i]}
			}
			repairs, leftover := rules.RepairFromXp(pieces, worth, c.ownDice())
			worth = leftover
			for i, n := range repairs {
				if n <= 0 {
					continue
				}
				slot := windowSlots[i]
				stack := inv.Slots[slot]
				stack.Damage -= n
				mend := slotWear{slot: slot}
				mend.payload, mend.visible = c.setSlotUnder(inv, slot, stack)
				mended = append(mended, mend)
			}
		})
	}

	if worth > 0 {
		c.GiveExperiencePoints(worth)
	}

	for _, mend := range mended {
		c.tellWear(mend)
	}

	s.orbsMu.Lock()
	watchers := trackedWatchers(take.orb.tracked)
	s.orbsMu.Unlock()
	s.tellPickup(c.theWorld(), watchers, c, pickupItemPayload(take.orb.orb.ID, c.player.EntityID, 1))
	if take.orb.orb.Dead {
		s.entityDestroyed(take.orb.uuid)
		s.broadcastWorld(c.theWorld(), protocol.IDPlayRemoveEntities,
			removeEntitiesPayload([]int32{take.orb.orb.ID}))
	}
}

func (s *Server) spawnOrb(w *world.World, x, y, z, vx, vy, vz float64, value int) *orbEntity {
	it := s.newOrbEntity(w, x, y, z, vx, vy, vz, value)
	s.registerOrb(it)
	return it
}

func (s *Server) newOrbEntity(w *world.World, x, y, z, vx, vy, vz float64, value int) *orbEntity {
	id := s.nextEntity()
	return &orbEntity{
		orb:    entity.NewOrb(id, x, y, z, vx, vy, vz, value, s.entitySeed(id)),
		uuid:   uuid.New(),
		w:      w,
		sentVX: vx, sentVY: vy, sentVZ: vz,
	}
}

func (s *Server) registerOrb(it *orbEntity) { orbTracker.register(s, it) }

func (s *Server) spawnOrbs(w *world.World, x, y, z float64, total int) {
	s.spawnOrbsDirected(w, x, y, z, 0, 0, 0, total)
}

func (s *Server) spawnOrbsDirected(w *world.World, x, y, z, dx, dy, dz float64, total int) {
	for _, value := range rules.OrbValueSplit(total) {
		if s.mergeOrbAt(w, x, y, z, value) {
			continue
		}
		vx, vy, vz, ox, oy, oz := entity.DirectedOrbPop(s.popRng, dx, dy, dz)
		s.spawnOrb(w, x+ox, y+oy, z+oz, vx, vy, vz, value)
	}
}

func (s *Server) orbPopVector() (vx, vy, vz float64) {
	return entity.OrbPopVector(s.popRng)
}

func (s *Server) mergeOrbAt(w *world.World, x, y, z float64, value int) bool {
	shift := int32(s.popRng.Intn(40))
	s.orbsMu.Lock()
	defer s.orbsMu.Unlock()
	for _, it := range s.orbs {
		if it.w != w || !it.orb.TakesAward(x, y, z, value, shift) {
			continue
		}
		it.orb.Count++
		it.orb.Age = 0
		return true
	}
	return false
}

func orbPairing(it *orbEntity) []outbound {
	return it.seatPairing(spawnAndMetadata(orbSpawnPayload(it), orbMetadataPayload(it)))
}

func orbSpawnPayload(it *orbEntity) []byte {
	return spawnEntityPayload(spawnEntity{
		id: it.orb.ID, uuid: it.uuid, typ: protocol.EntityTypeExperienceOrb,
		x: it.orb.X, y: it.orb.Y, z: it.orb.Z,
		vx: it.orb.VX, vy: it.orb.VY, vz: it.orb.VZ,
	})
}

func orbMetadataPayload(it *orbEntity) []byte {
	return metadataChanges(it.orb.ID, orbDefaultFields, orbFields(it))
}

var orbDefaultFields = orbFields(&orbEntity{orb: &entity.Orb{}})

func orbFields(it *orbEntity) metaFields {
	var m metaFields
	m.add(protocol.MetadataIndexEntityFlags, protocol.MetadataByte, func(b *protocol.Buffer) { b.PutU8(it.look.flags(false)) })
	it.look.addSilentField(&m)
	m.add(protocol.MetadataIndexNoGravity, protocol.MetadataBoolean, func(b *protocol.Buffer) { b.PutBool(it.orb.NoGravity) })
	m.add(protocol.MetadataIndexTicksFrozen, protocol.MetadataVarInt, func(b *protocol.Buffer) { b.PutVarInt(int32(it.orb.TicksFrozen)) })
	m.add(protocol.MetadataIndexOrbValue, protocol.MetadataVarInt, func(b *protocol.Buffer) { b.PutVarInt(int32(it.orb.Value)) })
	it.custom.addFields(&m)
	return m
}

func (s *Server) killOrb(it *orbEntity) {
	s.orbsMu.Lock()
	it.orb.Dead = true
	s.orbHasDead = true
	s.orbsMu.Unlock()
	s.entityDestroyed(it.uuid)
	s.broadcastWorld(it.w, protocol.IDPlayRemoveEntities,
		removeEntitiesPayload([]int32{it.orb.ID}))
}

func (s *Server) teleportOrb(it *orbEntity, to player.Position, by string) {
	orbTracker.teleport(s, it, func() {
		it.orb.SetPos(to.X, to.Y, to.Z)
		it.orb.VX, it.orb.VY, it.orb.VZ = 0, 0, 0
		it.look.yaw, it.look.pitch = to.Yaw, to.Pitch
	})
	logTeleported("orb", to, by)
}

func (s *Server) orbTwinAt(it *orbEntity, to *dimension, pos player.Position) *orbEntity {
	twin := orbOfTag(s, to.w, orbTag(it).Entries())
	if twin == nil {
		return nil
	}
	twin.orb.SetPos(pos.X, pos.Y, pos.Z)
	return twin
}

func (s *Server) finishOrbTravel(it *orbEntity, kind rules.PortalKind) {
	pos := player.Position{X: it.orb.X, Y: it.orb.Y, Z: it.orb.Z}
	s.crossPortal(it.w, it.orb.ID, pos, kind, func(to *dimension, spot world.SpawnPos, _ [2]int32) func() {
		twin := s.orbTwinAt(it, to, standingAt(spot))
		if twin == nil {
			slog.Error("could not carry an orb across a portal", "value", it.orb.Value)
			return nil
		}
		return func() {
			s.registerOrb(twin)
			slog.Debug("orb travelled through a portal",
				"to", to.name, "x", twin.orb.X, "y", twin.orb.Y, "z", twin.orb.Z)
		}
	}, func() {
		s.orbsMu.Lock()
		s.orbs = append(s.orbs, it)
		orbTracker.file(s, it)
		s.orbsMu.Unlock()
	})
}
