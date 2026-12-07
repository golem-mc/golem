package server

import (
	"cmp"
	"math"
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

// Lock order: fireworks, mobs.

type fireworkEntity struct {
	bodySeat
	rocket *entity.Firework
	w      *world.World
	uuid   uuid.UUID
	stack  protocol.ItemStack
	bodyTrack[struct{}]
	shotMark

	portal rules.EntityPortal

	ownerID   int32
	ownerUUID uuid.UUID

	tags nbt.StringSet

	custom customName
	look   entityLook

	fire bool

	skipStep bool

	spawning bool
}

var fireworkTracker = trackedKind[*fireworkEntity, struct{}]{
	twinAt:       posTwin((*Server).fireworkTwinAt),
	setDead:      func(it *fireworkEntity) { it.rocket.Dead = true },
	unlistOnKill: true,
	isHeld:       func(it *fireworkEntity) bool { return it.held },
	label:        "firework",
	setPos: func(_ *Server, it *fireworkEntity, to player.Position) {
		it.rocket.SetPos(to.X, to.Y, to.Z)
		it.rocket.VX, it.rocket.VY, it.rocket.VZ = 0, 0, 0
		it.rocket.Yaw, it.rocket.Pitch = to.Yaw, to.Pitch
	},
	vel:              func(it *fireworkEntity) (vx, vy, vz *float64) { return &it.rocket.VX, &it.rocket.VY, &it.rocket.VZ },
	portal:           func(it *fireworkEntity) *rules.EntityPortal { return &it.portal },
	gatewaySet:       func(_ *Server, it *fireworkEntity, to player.Position) { it.rocket.SetPos(to.X, to.Y, to.Z) },
	invalidatePiston: func(dim *dimension) { dim.pistons.fireworks.built = false },
	pistonBit:        pistonFireworks,
	admitsType:       func(typ string) bool { return typ == fireworkEntityID },
	rangeChunks:      registry.EntityTypeFireworkRocket.Size().TrackingRange,
	interval:         registry.EntityTypeFireworkRocket.Size().UpdateInterval,
	frozenSchedule:   true,
	lock:             func(s *Server) *sync.Mutex { return &s.fireworksMu },
	list:             func(s *Server) *[]*fireworkEntity { return &s.fireworks },
	chunks:           func(s *Server) *entity.ChunkIndex[*fireworkEntity] { return &s.fireworkChunks },
	filing:           func(it *fireworkEntity) *entity.Filing { return &it.rocket.Filing },
	uuid:             func(it *fireworkEntity) uuid.UUID { return it.uuid },
	track:            func(it *fireworkEntity) *bodyTrack[struct{}] { return &it.bodyTrack },
	world:            func(it *fireworkEntity) *world.World { return it.w },
	id:               func(it *fireworkEntity) int32 { return it.rocket.ID },
	dead:             func(it *fireworkEntity) bool { return it.rocket.Dead },
	crossed: func(s *Server, it *fireworkEntity, at player.Position) {
		it.rocket.VX, it.rocket.VY, it.rocket.VZ = 0, 0, 0
		it.rocket.Yaw, it.rocket.Pitch = at.Yaw, at.Pitch
	},
	box: func(it *fireworkEntity) [6]float64 { return corners(it.rocket.BlastBox()) },
	pose: func(it *fireworkEntity) bodyPose {
		r := it.rocket
		return bodyPose{x: r.X, y: r.Y, z: r.Z, yaw: r.Yaw, pitch: r.Pitch}
	},
	pairing: fireworkPairing,
	seat:    (*fireworkEntity).riderSeat,

	portalDimensions: func(*fireworkEntity) (float64, float64) { return 0.25, 0.25 },
}

func (c *client) handleUseFirework(hand int32) bool {
	if !c.fallFlying.Load() {
		return false
	}
	if c.player.Vitals().Dead {
		return false
	}
	mode := c.player.GameMode()
	if mode == protocol.GameModeSpectator {
		return false
	}
	held := c.heldItem(hand)
	if registry.Item(held.ItemID) != registry.ItemFireworkRocket {
		return false
	}
	pos := c.player.Position()
	if c.dropAllLeashConnections() {
		c.srv.broadcastSoundID(c.theWorld(), knotSoundBreak, protocol.SoundCategoryNeutral,
			pos.X, pos.Y, pos.Z, 1, 1)
	}
	c.srv.spawnFirework(c.theWorld(), held, pos.X, pos.Y, pos.Z,
		c.player.EntityID, c.player.UUID, c.player.EntityID)
	c.awardUsedHeld(hand)
	if mode != protocol.GameModeCreative {
		if err := c.consumeHeld(hand); err != nil {
			return false
		}
	}
	return true
}

func (c *client) launchFireworkOnFace(hand, x, y, z, face int32, cursorX, cursorY, cursorZ float32) (useOnResult, error) {
	if c.fallFlying.Load() {
		return useOnPass, nil
	}
	held := c.heldItem(hand)
	if registry.Item(held.ItemID) != registry.ItemFireworkRocket {
		return useOnPass, nil
	}
	if face < 0 || int(face) >= len(protocol.FaceOffset) {
		return useOnRejected, nil
	}
	nx, ny, nz := protocol.FaceOffset[face][0], protocol.FaceOffset[face][1], protocol.FaceOffset[face][2]
	it := c.srv.spawnFirework(c.theWorld(), held,
		float64(x)+float64(cursorX)+float64(nx)*entity.FireworkPlaceOffset,
		float64(y)+float64(cursorY)+float64(ny)*entity.FireworkPlaceOffset,
		float64(z)+float64(cursorZ)+float64(nz)*entity.FireworkPlaceOffset,
		c.player.EntityID, c.player.UUID, 0)
	if it == nil {
		return useOnRejected, nil
	}
	c.awardUsedHeld(hand)
	if c.player.GameMode() != protocol.GameModeCreative {
		if err := c.consumeHeld(hand); err != nil {
			return useOnConsumed, err
		}
	}
	return useOnConsumed, nil
}

func (s *Server) spawnFirework(w *world.World, stack protocol.ItemStack, x, y, z float64,
	ownerID int32, ownerUUID uuid.UUID, attached int32) *fireworkEntity {
	it := s.newFirework(w, stack, x, y, z, ownerID, ownerUUID, attached)
	if !s.launchFirework(it) {
		return nil
	}
	return it
}

func (s *Server) launchFireworkFromStack(it *fireworkEntity) {
	stack := it.stack
	it.spawning = len(stack.Enchantments) > 0
	if s.launchFirework(it) && it.spawning {
		s.spawnEffects(spawnedProjectile{w: it.w, typ: protocol.EntityTypeFireworkRocket, body: it}, stack, protocol.ItemStack{})
	}
}

func fireworkFlight(stack protocol.ItemStack) (flight, explosions int32) {
	if stack.Removes(protocol.DataComponentFireworks) {
		return 0, 0
	}
	flight = 1
	if fw, ok := stack.FireworksOf(); ok {
		flight, explosions = fw.FlightDuration, fw.Explosions
	}
	return flight, explosions
}

func (s *Server) newFirework(w *world.World, stack protocol.ItemStack, x, y, z float64,
	ownerID int32, ownerUUID uuid.UUID, attached int32) *fireworkEntity {
	flight, explosions := fireworkFlight(stack)
	id := s.nextEntity()
	rocket := entity.NewFirework(id, x, y, z, ownerID, flight, explosions, attached,
		s.entitySeed(id))
	it := &fireworkEntity{
		rocket:    rocket,
		w:         w,
		uuid:      uuid.New(),
		stack:     stack,
		ownerID:   ownerID,
		ownerUUID: ownerUUID,
	}
	return it
}

func (s *Server) fireworkOfTag(w *world.World, compound nbt.Compound) *fireworkEntity {
	x, y, z, ok := entityPositionOfTag(compound)
	if !ok {
		return nil
	}
	identity, ok := entityUUIDOfTag(compound)
	if !ok {
		return nil
	}
	id := s.nextEntity()
	it := &fireworkEntity{rocket: entity.NewFirework(id, x, y, z, 0, 0, 0, 0, s.entitySeed(id)), w: w, uuid: identity}
	applyFireworkTag(it, compound)
	return it
}

func applyFireworkTag(it *fireworkEntity, compound nbt.Compound) {
	if x, y, z, ok := entityPositionOfTag(compound); ok {
		it.rocket.SetPos(x, y, z)
	}
	var carried protocol.ItemStack
	if stack, ok := nbt.Get[nbt.Compound](compound, "FireworksItem"); ok {
		carried, _ = registry.StoredStack(stack)
	}
	if carried.Empty() {
		carried = protocol.ItemStack{ItemID: int32(registry.ItemFireworkRocket), Count: 1}
	}
	explosions := int32(0)
	if fw, ok := carried.FireworksOf(); ok {
		explosions = fw.Explosions
	}

	rocket := it.rocket
	rocket.VX, rocket.VY, rocket.VZ = entityMotionOfTag(compound)
	rocket.Yaw, rocket.Pitch = entityRotationOfTag(compound)
	rocket.Restore(intFieldOf(compound, "Life"), intFieldOf(compound, "LifeTime"), nbt.BoolField(compound, "ShotAtAngle"), nbt.BoolField(compound, "LeftOwner"))
	rocket.Explosions = int(explosions)
	it.stack = carried
	it.ownerUUID = entityUUIDFieldOf(compound, "Owner")
	it.shot = nbt.BoolField(compound, "HasBeenShot")
	it.portal.Cooldown = portalCooldownOf(compound)
	it.tags.Reset(tagsOfTag(compound))
	it.custom = customNameOfTag(compound)
	it.look = entityLookOf(compound)
	rocket.FireTicks = int(shortFieldOf(compound, "Fire"))
	rocket.TicksFrozen = ticksFrozenOfTag(compound)
}

func fireworkPairing(it *fireworkEntity) []outbound {
	return it.seatPairing(spawnAndMetadata(fireworkSpawnPayload(it), fireworkMetadataPayload(it)))
}

// Hold the fireworks lock while copying a registered rocket.
func (s *Server) fireworkTwinAt(it *fireworkEntity, to *dimension, pos player.Position) *fireworkEntity {
	body := *it.rocket
	body.ID = s.nextEntity()
	body.SetPos(pos.X, pos.Y, pos.Z)
	track := it.bodyTrack
	track.tracked = nil
	return &fireworkEntity{
		rocket: &body, w: to.w, uuid: it.uuid, stack: it.stack,
		bodyTrack: track, shotMark: it.shotMark, portal: it.portal,
		ownerID: it.ownerID, ownerUUID: it.ownerUUID, tags: nbt.NewStringSet(it.tags.Values()),
		custom: it.custom, look: it.look, fire: it.fire, skipStep: it.skipStep, spawning: it.spawning,
	}
}

func fireworkSpawnPayload(it *fireworkEntity) []byte {
	r := it.rocket
	return spawnEntityPayload(spawnEntity{
		id: r.ID, uuid: it.uuid, typ: protocol.EntityTypeFireworkRocket,
		x: r.X, y: r.Y, z: r.Z,
		vx: r.VX, vy: r.VY, vz: r.VZ,
		pitch: encodeAngle(r.Pitch),
		yaw:   encodeAngle(r.Yaw),
		data:  r.OwnerID,
	})
}

func fireworkMetadataPayload(it *fireworkEntity) []byte {
	return fireworkMetadataTable(it, nil)
}

type fireworkMetadataState struct {
	stack             protocol.ItemStack
	name              customName
	attached          int32
	shotAtAngle       bool
	flags             uint8
	silent, noGravity bool
	frozen            int32
}

func fireworkBurnDelta(it *fireworkEntity) *outbound {
	burning := it.rocket.FireTicks > 0 || it.look.visualFire
	if burning == it.fire && it.rocket.TicksFrozen == it.sentFrozen {
		return nil
	}
	was := fireworkMetadataStateOf(it)
	was.frozen = int32(it.sentFrozen)
	it.fire, it.sentFrozen = burning, it.rocket.TicksFrozen
	data := fireworkMetadataTable(it, &was)
	if data == nil {
		return nil
	}
	return &outbound{id: protocol.IDPlayEntityMetadata, data: data}
}

func fireworkMetadataStateOf(it *fireworkEntity) fireworkMetadataState {
	return fireworkMetadataState{stack: it.stack, name: it.custom,
		attached: it.rocket.AttachedTo, shotAtAngle: it.rocket.ShotAtAngle,
		flags: it.look.flagsWithFire(it.fire), silent: it.look.silent, noGravity: it.look.noGravity,
		frozen: int32(it.rocket.TicksFrozen)}
}

func fireworkMetadataTable(it *fireworkEntity, was *fireworkMetadataState) []byte {
	now := fireworkMetadataStateOf(it)
	spawn := was == nil
	if spawn {
		was = &fireworkMetadataState{}
	}
	var b protocol.Buffer
	b.PutVarInt(it.rocket.ID)
	head := b.Len()
	if now.flags != was.flags {
		b.PutMetadata(protocol.MetadataIndexEntityFlags, protocol.MetadataByte)
		b.PutU8(now.flags)
	}
	it.look.putSilent(&b, was.silent)
	it.look.putNoGravity(&b, was.noGravity)
	if now.frozen != was.frozen {
		b.PutMetadata(protocol.MetadataIndexTicksFrozen, protocol.MetadataVarInt)
		b.PutVarInt(now.frozen)
	}
	if spawn || !now.stack.Equal(was.stack) {
		b.PutMetadata(protocol.MetadataIndexItemSlot, protocol.MetadataSlot)
		b.PutSlot(now.stack)
	}
	if now.attached != was.attached {
		b.PutMetadata(protocol.MetadataIndexFireworkAttachedTo, protocol.MetadataOptionalVarInt)
		if now.attached != 0 {
			b.PutVarInt(now.attached + 1)
		} else {
			b.PutVarInt(0)
		}
	}
	if now.shotAtAngle != was.shotAtAngle {
		b.PutMetadata(protocol.MetadataIndexFireworkShotAtAngle, protocol.MetadataBoolean)
		b.PutBool(now.shotAtAngle)
	}
	now.name.putMetadata(&b, was.name)
	if b.Len() == head {
		return nil
	}
	b.EndMetadata()
	return b.Bytes()
}

type fireworkBurst struct {
	it         *fireworkEntity
	x, y, z    float64
	attached   *client
	explosions int

	watchers []uuid.UUID
}

const fireworkLaunchVolume = 3.0

type fireworkWatcher struct {
	c           *client
	pos         player.Position
	movement    player.Velocity
	chunkRadius int32
}

func fireworkWatchers(clients []*client) map[*world.World][]fireworkWatcher {
	watchers := make(map[*world.World][]fireworkWatcher)
	for _, c := range clients {
		if c.player == nil {
			continue
		}
		pos := c.player.Position()
		watchers[c.theWorld()] = append(watchers[c.theWorld()], fireworkWatcher{
			c: c, pos: pos, movement: c.player.KnownMovement(), chunkRadius: c.chunkRadius(),
		})
	}
	for _, list := range watchers {
		slices.SortFunc(list, func(a, b fireworkWatcher) int {
			return cmp.Compare(a.c.player.EntityID, b.c.player.EntityID)
		})
	}
	return watchers
}

func fireworkLaunchSound(it *fireworkEntity, watchers []fireworkWatcher, sounds *sendList) {
	r := it.rocket
	earshot := soundRange(fireworkLaunchVolume)
	launch := soundEffectIDAt(registry.SoundEntityFireworkRocketLaunch,
		protocol.SoundCategoryAmbient, r.X, r.Y, r.Z, fireworkLaunchVolume, 1.0)
	for _, watch := range watchers {
		if entity.Dist2(r.X, r.Y, r.Z, watch.pos.X, watch.pos.Y, watch.pos.Z) < earshot*earshot {
			sounds.add(watch.c, outbound{id: protocol.IDPlaySoundEffect, data: launch})
		}
	}
}

func fireworkTargetOrder(a, b entity.ArrowTarget) int { return cmp.Compare(a.EntityID, b.EntityID) }

type fireworkMobArea struct {
	herd       *mobHerd
	chunks     chunkArea
	minY, maxY float64
	attached   int32
}

type fireworkMobQuery struct {
	last  fireworkMobArea
	count int
}

func (q *fireworkMobQuery) collect(targets []entity.ArrowTarget, h *mobHerd, box entity.AABB, attached int32, roots map[int32]int32) []entity.ArrowTarget {
	minX, minY, minZ, maxX, maxY, maxZ := box.Corners()
	bounds := [6]float64{minX, minY, minZ, maxX, maxY, maxZ}
	area, indexed := smallChunkArea(&bounds)
	var key fireworkMobArea
	if indexed {
		key = fireworkMobArea{herd: h, chunks: area, minY: minY, maxY: maxY, attached: attached}
		if key == q.last {
			return targets[:q.count]
		}
	}
	targets = targets[:0]
	h.mobsInArea(area, indexed, func(m *entity.Mob) bool {
		if m.ID == attached || m.Type == entity.TypeEnderDragon {
			return true
		}
		if m.Type == entity.TypeShulker {
			_, bottom, _, _, top, _ := m.BlastBox()
			if bottom > maxY || top < minY {
				return true
			}
		} else if m.Y > maxY || m.Y+m.BbHeight() < minY {
			return true
		}
		targets = entity.MobProjectileTargets(targets, m, mobEntityType(m.Type), roots[m.ID])
		return true
	})
	for _, m := range h.dragonBodies {
		if m.ID != attached {
			targets = entity.MobProjectileTargets(targets, m, mobEntityType(m.Type), roots[m.ID])
		}
	}
	slices.SortFunc(targets, fireworkTargetOrder)
	q.last, q.count = key, len(targets)
	return targets
}

func (s *Server) fireworkReach() *thrownReach {
	var b reachBuilder
	s.lockTick(&s.fireworksMu)
	defer s.unlockTick(&s.fireworksMu)
	for _, it := range s.fireworks {
		if it.rocket.Dead {
			continue
		}
		if it.rocket.AttachedTo != 0 {
			return &thrownReach{whole: true}
		}
		box := it.rocket.MoveBox(nil).Bounds()
		b.add(it.w, &box)
	}
	return b.reach()
}

func (s *Server) tickFireworks() {
	s.lockTick(&s.fireworksMu)
	none := len(s.fireworks) == 0
	s.unlockTick(&s.fireworksMu)
	if none {
		return
	}
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()

	watchers := fireworkWatchers(clients)
	near := nearbyWorlds(watchers, func(watch fireworkWatcher) trackingWatcher {
		return trackingWatcher{c: watch.c, x: watch.pos.X, z: watch.pos.Z, chunkRadius: watch.chunkRadius}
	})
	defer releaseNearbyWorlds(near)

	var (
		out             trackSends
		motions, sounds sendList
		removals        = make(map[*world.World][]int32)
		bursts          []fireworkBurst
		mobHits         []thrownMobHit
		gates           []gatewayTouch
		targetHits      []targetBlockHit
		projectileHits  []projectileBlockHit
		splashes        []projectileSplash
		fizzles         []burnSpot
		landings        []projectileLanding
		shots           []projectileShot
		deflects        []breezeDeflect
	)

	reach := s.fireworkReach()
	boatsByWorld, _, boatRoots := s.boatSnapshots(reach)
	for _, boats := range boatsByWorld {
		slices.SortFunc(boats, fireworkTargetOrder)
	}
	fixtures := s.readProjectileTargetSnapshots(reach)
	gate := s.newEntityGate()
	var held []*fireworkEntity
	defer func() { fireworkTracker.dormantPass(s, held) }()
	s.lockTick(&s.fireworksMu)
	s.lockTick(&s.mobsMu)
	var mobQuery fireworkMobQuery
	targets := s.fireworkTargets[:0]
	var travels []portalTravel[*fireworkEntity]
	portalAlive := s.fireworks[:0]
	for _, it := range s.fireworks {
		if it.rocket.Dead || it.skipStep || it.spawning || it.rocket.AttachedTo != 0 || it.riding() {
			portalAlive = append(portalAlive, it)
			continue
		}
		_, kind, due := gate.stepPortal(it.w, it.rocket.X, it.rocket.Y, it.rocket.Z, &it.portal, projectileCooldownTicks)
		if due {
			fireworkTracker.unfile(it)
			travels = append(travels, portalTravel[*fireworkEntity]{it: it, kind: kind})
			continue
		}
		portalAlive = append(portalAlive, it)
	}
	s.fireworks = portalAlive
	alive := s.fireworks[:0]
	for _, it := range s.fireworks {
		if it.rocket.Dead {
			fireworkTracker.unfile(it)
			continue // the life ran out before this tick
		}
		if it.skipStep { // shot by a mob this tick; vanilla: EntityTickList.forEach
			it.skipStep = false
			alive = append(alive, it)
			continue
		}
		if it.spawning || !gate.ticks(it.w, it.rocket.X, it.rocket.Z) {
			held = append(held, it)
			alive = append(alive, it)
			continue
		}

		var carrier *entity.FireworkCarrier
		if it.rocket.AttachedTo != 0 {
			for _, watch := range watchers[it.w] {
				if watch.c.player.EntityID == it.rocket.AttachedTo {
					pos := watch.pos
					carrier = &entity.FireworkCarrier{
						X: pos.X, Y: pos.Y, Z: pos.Z,
						VX: watch.movement.X, VY: watch.movement.Y, VZ: watch.movement.Z,
						Yaw: pos.Yaw,
					}
				}
			}
		}

		dim := s.dimensionOfWorld(it.w)
		targets = mobQuery.collect(targets, dim.mobs, it.rocket.MoveBox(carrier), it.rocket.AttachedTo, boatRoots)
		for _, watch := range watchers[it.w] {
			if watch.c.player.EntityID == it.rocket.AttachedTo {
				continue
			}
			target := watch.c.projectileTarget(watch.pos, projectileUnhittable(watch.c))
			target.RootVehicle = boatRoots[watch.c.player.EntityID]
			targets = append(targets, target)
		}
		targets = append(targets, boatsByWorld[it.w]...)
		targets = fixtures.appendHangings(targets, it.w)
		targets = append(targets, fixtures.cushions[it.w]...)
		targets = append(targets, fixtures.blocklike[it.w]...)
		targets = append(targets, fixtures.stands[it.w]...)
		targets = append(targets, fixtures.crystals[it.w]...)
		targets = append(targets, fixtures.projectiles[it.w]...)
		var owner *entity.ArrowTarget
		ownerID := it.rocket.OwnerID
		var mountedOwner entity.ArrowTarget
		if !it.rocket.LeftOwner && ownerID != 0 && ownerID != it.rocket.AttachedTo {
			for i := range targets {
				if targets[i].EntityID == ownerID {
					owner = &targets[i]
					break
				}
			}
			if owner == nil && boatRoots[ownerID] != 0 {
				if source := s.mobByEntityIDLocked(it.w, ownerID); source != nil {
					mountedOwner = entity.MobTarget(ownerID, mobEntityType(source.mob.Type), source.mob)
					mountedOwner.RootVehicle = boatRoots[ownerID]
					owner = &mountedOwner
				}
			}
		}

		from := it.rocket.Box()
		first := it.rocket.Life == 0
		it.queue(&shots, it.w, it.rocket.X, it.rocket.Y, it.rocket.Z, it.ownerUUID)
		if it.riding() {
			it.rocket.VX, it.rocket.VY, it.rocket.VZ = 0, 0, 0
		}
		for _, ev := range it.rocket.Step(it.w, owner, carrier, targets) {
			if ev.Kind == entity.FireworkHitTarget {
				landings = append(landings, projectileLanding{w: it.w, x: ev.X, y: ev.Y, z: ev.Z, ownerUUID: it.ownerUUID})
			}
			if ev.Kind == entity.FireworkDeflected {
				if source := s.mobByEntityIDLocked(it.w, ev.Target.EntityID); source != nil {
					if deflect, ok := deflectedBy(it.w, source.mob); ok {
						deflects = append(deflects, deflect)
					}
				}
			}
			if ev.Kind == entity.FireworkExtinguished {
				fizzles = append(fizzles, burnSpot{it.w, ev.X, ev.Y, ev.Z})
			}
			if ev.Kind == entity.FireworkSplashed {
				splashes = append(splashes, projectileSplash{w: it.w, x: ev.X, y: ev.Y, z: ev.Z,
					volume: ev.Volume, pitch: ev.Pitch, owner: it.ownerUUID})
			}
			if ev.Kind != entity.FireworkHitBlock {
				continue
			}
			landings = append(landings, blockProjectileLanding(it.w, ev.BlockHit, it.ownerUUID))
			if !ev.BlockHit.Border && isTargetBlock(ev.BlockHit.State) {
				targetHits = append(targetHits, targetBlockHit{w: it.w, block: ev.BlockHit, ownerID: it.rocket.OwnerID})
			}
			if !ev.BlockHit.Border && isProjectileHitBlock(ev.BlockHit.State) {
				projectileHits = append(projectileHits, projectileBlockHit{w: it.w, block: ev.BlockHit, fire: it.rocket.FireTicks > 0,
					entityType: protocol.EntityTypeFireworkRocket, ownerID: it.rocket.OwnerID, ownerUUID: it.ownerUUID})
			}
		}

		if first && !it.look.silent {
			fireworkLaunchSound(it, watchers[it.w], &sounds)
		}

		if it.rocket.Dead {
			burst := fireworkBurst{it: it, x: it.rocket.X, y: it.rocket.Y, z: it.rocket.Z,
				explosions: it.rocket.Explosions, watchers: trackedWatchers(it.tracked)}
			for _, watch := range watchers[it.w] {
				if watch.c.player.EntityID == it.rocket.AttachedTo {
					burst.attached = watch.c
				}
			}
			bursts = append(bursts, burst)
			s.recordImpact(it.w, fireworkTracker.box(it), false)
			fireworkTracker.unfile(it)
			removals[it.w] = append(removals[it.w], it.rocket.ID)
			s.entityDestroyed(it.uuid)
			continue
		}

		if it.rocket.AttachedTo == 0 {
			if gx, gy, gz, ok := entity.EndGatewayInside(it.w, from, it.rocket.Box()); ok {
				gates = append(gates, gatewayTouch{
					w: it.w, x: gx, y: gy, z: gz, mu: &s.fireworksMu,
					portal: &it.portal, cooldown: projectileCooldownTicks,
					move: func(to player.Position) { fireworkTracker.gatewayMove(s, it, to) },
				})
			}
		}
		body := fireworkTracker.body(it)
		meta := fireworkBurnDelta(it)
		mt := body.schedule(meta != nil)
		var motion *outbound
		if mt.gate && it.motionDue(it.rocket.VX, it.rocket.VY, it.rocket.VZ, false) {
			motion = &outbound{id: protocol.IDPlaySetEntityMotion,
				data: entityVelocityPayload(it.rocket.ID, it.rocket.VX, it.rocket.VY, it.rocket.VZ)}
		}

		for _, i := range body.watchers(near[it.w]) {
			watch := watchers[it.w][i]
			if watch.c.theWorld() != it.w {
				continue // crossed to another dimension since the snapshot
			}
			shows := len(out.shows)
			was, seen := body.settle(watch.c, watch.pos.X, watch.pos.Z, watch.chunkRadius, &out)
			if !seen || !mt.gate {
				continue
			}
			if motion != nil {
				motions.add(watch.c, *motion)
			}
			if meta != nil && len(out.shows) == shows {
				motions.add(watch.c, *meta)
			}
			body.moveTold(was, watch.c, mt, &out)
		}
		alive = append(alive, it)
	}
	s.fireworks = alive
	s.fireworkTargets = targets[:0]

	for _, burst := range bursts {
		mobHits = s.burstMobsLocked(mobHits, burst, clients)
	}
	protection := s.takeMobProtection()
	s.unlockTick(&s.mobsMu)
	s.unlockTick(&s.fireworksMu)
	for _, tr := range travels {
		fireworkTracker.crossPortal(s, tr.it, tr.kind, func(b *fireworkEntity) { fireworkTracker.register(s, b) }, func(to *world.World, at player.Position) (*fireworkEntity, bool) {
			return s.fireworkTwinAt(tr.it, s.dimensionOfWorld(to), at), true
		}, nil)
	}
	applyEach(s, splashes, (*Server).splashProjectile)
	applyEach(s, fizzles, (*Server).fizzleVehicle)
	applyEach(s, deflects, (*Server).playBreezeDeflect)
	s.touchGateways(gates)
	s.hitTargetBlocks(targetHits)
	s.hitProjectileBlocks(projectileHits)

	s.announceBursts(bursts)
	applyEach(s, shots, (*Server).projectileShootEvent)
	applyEach(s, landings, (*Server).projectileLandEvent)

	s.burstArmorStands(bursts)
	s.burstMannequins(bursts)

	for _, burst := range bursts {
		amount := rules.FireworkBurstDamage(burst.explosions)
		if amount <= 0 {
			continue
		}
		cause := &damageCause{
			entityID: burst.it.ownerID,
			directID: causeEntityID(&damageCause{entityID: burst.it.rocket.ID}),
			x:        burst.x, y: burst.y, z: burst.z,
		}
		if burst.attached != nil {
			burst.attached.hurt(amount, rules.DamageTypeFireworks, cause)
		}
		for _, watch := range watchers[burst.it.w] {
			c := watch.c
			if c.player.EntityID == burst.it.rocket.AttachedTo {
				continue // the riding player's hurt is the attached one's
			}
			pos := watch.pos
			d := math.Sqrt(entity.Dist2(burst.x, burst.y, burst.z, pos.X, pos.Y, pos.Z))
			if !rules.FireworkBurstInBurstRange(d) {
				continue
			}
			dims := c.dims(c.player.Appearance().Pose)
			hw := dims.Width / 2
			if !rules.FireworkBurstVisible(burst.it.w,
				burst.x, burst.y, burst.z,
				pos.X-hw, pos.Y, pos.Z-hw,
				pos.X+hw, pos.Y+dims.Height, pos.Z+hw) {
				continue
			}
			c.hurt(rules.FireworkBurstFalloffDamage(amount, d), rules.DamageTypeFireworks, cause)
		}
	}

	for w, ids := range removals {
		s.broadcastWorld(w, protocol.IDPlayRemoveEntities, removeEntitiesPayload(ids))
	}
	out.send()
	motions.send()
	sounds.send()
	for _, hit := range mobHits {
		s.tellThrownMobHit(hit)
	}
	protection.tell()
}

func (c *client) tryToStartFallFlying() {
	if c.fallFlying.Load() || !c.canGlide() {
		c.stopFallFlying()
		return
	}
	pos := c.player.Position()
	if pos.OnGround || c.inLiquidForGlide() {
		c.stopFallFlying()
		return
	}
	if !c.glideAllowed(true) {
		c.stopFallFlying()
		return
	}
	c.fallFlying.Store(true)
	c.updateAppearance(func(*player.Appearance) {})
}

func (c *client) stopFallFlying() {
	if !c.fallFlying.Load() || !c.glideAllowed(false) || !c.fallFlying.Swap(false) {
		return
	}
	c.updateAppearance(func(*player.Appearance) {})
}

func (c *client) updateFallFlying() {
	if !c.fallFlying.Load() {
		c.fallFlyTicks = 0
		return
	}
	if c.player.Velocity().Y > -0.5 {
		c.player.UpdateVitals(func(v *player.Vitals) {
			if v.FallDistance > 1 {
				v.FallDistance = 1
			}
		})
	}
	if c.player.Position().OnGround || !c.canGlide() {
		c.stopFallFlying()
		return
	}
	if (c.fallFlyTicks+1)%10 == 0 {
		if (c.fallFlyTicks+1)%20 == 0 && c.player.GameMode() != protocol.GameModeCreative {
			c.wearGlider()
		}
		pos := c.player.Position()
		c.srv.gameEvent(c.theWorld(), rules.GameEventElytraGlide, pos.X, pos.Y, pos.Z, c.gameEventContext(0))
	}
	c.fallFlyTicks++
}

func (c *client) wearGlider() {
	var w slotWear
	slot, n := -1, int32(1)
	c.player.Inventory(func(inv *player.Inventory) {
		var usable []int
		for i, slot := range inv.EquipmentWindowSlots() {
			if rules.GliderUsable(inv.Slots[slot], player.EquipmentSlots[i]) {
				usable = append(usable, slot)
			}
		}
		if len(usable) == 0 {
			return
		}
		slot = usable[c.ownDice().Intn(len(usable))]
	})
	if slot < 0 {
		return
	}
	if asked := c.askWear(n, nil, slot); asked != nil {
		n = asked[0]
	}
	c.player.Inventory(func(inv *player.Inventory) {
		w = c.wearUnder(inv, slot, rules.ProcessDurabilityChange(inv.Slots[slot], n, c.ownDice()))
	})
	c.tellWear(w)
}

func (c *client) canGlide() bool {
	if c.isPassenger() || c.flying.Load() || rules.Levitating(c.player.Effects()) {
		return false
	}
	usable := false
	c.player.Inventory(func(inv *player.Inventory) {
		for i, slot := range inv.EquipmentWindowSlots() {
			if rules.GliderUsable(inv.Slots[slot], player.EquipmentSlots[i]) {
				usable = true
				return
			}
		}
	})
	return usable
}

func (c *client) inLiquidForGlide() bool {
	pos := c.player.Position()
	dims := c.dims(c.player.Appearance().Pose)
	inWater, inLava, _, _ := entity.BoxFluidContact(c.theWorld(), pos.X, pos.Y, pos.Z,
		dims.Width, dims.Height, pos.Y+dims.EyeHeight)
	return inWater || inLava
}

func (s *Server) announceBursts(bursts []fireworkBurst) {
	for _, burst := range bursts {
		s.tellWatchers(burst.it.w, burst.watchers, []outbound{{id: protocol.IDPlayEntityEvent,
			data: entityEventPayload(burst.it.rocket.ID, protocol.EntityStatusFireworkBurst)}})
	}
	for _, burst := range bursts {
		s.gameEvent(burst.it.w, rules.GameEventExplode, burst.x, burst.y, burst.z, rules.GameEventContext{Player: burst.it.ownerUUID})
	}
}

func (it *fireworkEntity) spawnedTarget(s *Server) enchantTarget {
	s.fireworksMu.Lock()
	defer s.fireworksMu.Unlock()
	r := it.rocket
	return enchantTarget{uuid: it.uuid, x: r.X, y: r.Y, z: r.Z, width: .25, height: .25, entityID: r.ID, causeID: it.ownerID}
}

func (it *fireworkEntity) spawnedSnapshot(s *Server) *entitySnapshot {
	s.fireworksMu.Lock()
	defer s.fireworksMu.Unlock()
	return s.snapshotOf(&fireworkEntityOps, it, nil)
}

func (it *fireworkEntity) spawned(s *Server) {
	s.fireworksMu.Lock()
	it.spawning = false
	s.fireworksMu.Unlock()
}

func (it *fireworkEntity) ignite(s *Server, ticks int32) {
	s.fireworksMu.Lock()
	it.rocket.FireTicks = max(it.rocket.FireTicks, int(ticks))
	s.fireworksMu.Unlock()
}
