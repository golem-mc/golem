package server

import (
	"cmp"
	"math"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// Read players and hulls before locking to step projectiles. Apply effects after unlocking.
func (s *Server) tickThrowables() {
	s.lockTick(&s.arrowsMu)
	loaded := len(s.thrown) > 0
	s.unlockTick(&s.arrowsMu)
	if !loaded {
		pendingPearls := false
		s.mu.RLock()
		for _, c := range s.clients {
			if c.pearlsOnJoin.Load() != nil {
				pendingPearls = true
				break
			}
		}
		s.mu.RUnlock()
		if !pendingPearls {
			return
		}
	}
	in := thrownTickInputs{worlds: make(map[*world.World]*thrownWorld)}
	gate := s.newEntityGate()
	s.readThrownTickInputs(&in, gate)
	for _, tw := range in.worlds {
		tw.nearby = nearbyFor(tw.watchers, func(w thrownWatcher) trackingWatcher {
			return trackingWatcher{c: w.c, x: w.pos.X, z: w.pos.Z, chunkRadius: w.chunkRadius}
		})
		defer tw.nearby.release()
	}
	var fx thrownEffects
	var held []*thrownEntity
	defer func() { thrownTracker.dormantPass(s, held) }()

	s.lockTick(&s.arrowsMu)
	s.lockTick(&s.mobsMu)
	s.crossThrownPortalsLocked(&fx, gate)
	alive := s.thrown[:0]
	for _, it := range s.thrown {
		if !it.throwable.Dead && !gate.ticks(it.w, it.throwable.X, it.throwable.Z) {
			alive = append(alive, it)
			held = append(held, it)
		} else if !it.throwable.Dead && s.stepThrown(&fx, &in, it) {
			alive = append(alive, it)
		} else {
			if it.throwable.Dead {
				s.entityDestroyed(it.uuid)
			}
			thrownTracker.unfile(it)
		}
	}
	s.thrown = alive
	protection := s.takeMobProtection()
	s.unlockTick(&s.mobsMu)
	s.unlockTick(&s.arrowsMu)

	fx.apply(s)
	protection.tell()
	s.resolveHitAsks(fx.hitAsks)
	s.fireBlockHits(fx.blockHits)
}

type thrownWatcher struct {
	c           *client
	pos         player.Position
	chunkRadius int32
	unhittable  bool
}

type thrownWorld struct {
	watchers []thrownWatcher
	nearby   *nearbyPlayers
	dim      *dimension
	bodies   arrowBodies
	frames   map[int32]entitySliver
	knots    map[int32]bool

	targets []entity.ArrowTarget
	index   map[int32]int
}

type thrownTickInputs struct {
	projectileTargetSnapshots
	clients []*client
	worlds  map[*world.World]*thrownWorld

	byUUID map[uuid.UUID]*client

	spitOwners map[uuid.UUID]int32

	boatsByWorld map[*world.World][]entity.ArrowTarget
	boatsByID    map[int32]bool
	boatRoots    map[int32]int32

	mobsNear []*entity.Mob

	targets []entity.ArrowTarget
	buf     []entity.ArrowTarget
}

func (s *Server) readThrownTickInputs(in *thrownTickInputs, gate entityGate) {
	s.mu.RLock()
	in.clients = make([]*client, 0, len(s.clients))
	for _, c := range s.clients {
		in.clients = append(in.clients, c)
	}
	s.mu.RUnlock()

	for _, c := range in.clients {
		if c.player == nil {
			continue
		}
		tw := in.world(c.theWorld())
		if tw.watchers == nil {
			tw.watchers = make([]thrownWatcher, 0, len(in.clients))
		}
		tw.watchers = append(tw.watchers, thrownWatcher{c: c, pos: c.player.Position(),
			chunkRadius: c.chunkRadius(), unhittable: projectileUnhittable(c)})
	}
	for _, c := range in.clients {
		saved := c.pearlsOnJoin.Swap(nil)
		if saved == nil {
			continue
		}
		if c.clientLoaded() {
			s.raisePlayerPearls(c, *saved)
		} else {
			c.pearlsOnJoin.Store(saved)
		}
	}
	s.lockTick(&s.arrowsMu)
	var reach *thrownReach
	var reaches []hullReach
	flying := false
	for _, it := range s.thrown {
		if it.flies(gate) {
			flying = true
			break
		}
	}
	if flying {
		reach = s.thrownReachLocked(gate)
		reaches = make([]hullReach, 0, len(s.thrown))
		for _, it := range s.thrown {
			if it.flies(gate) {
				reaches = append(reaches, hullReach{w: it.w, box: thrownReachBox(it.throwable)})
				if it.throwable.Kind == entity.ThrownLlamaSpit && it.ownerUUID != uuid.Nil {
					if in.spitOwners == nil {
						in.spitOwners = make(map[uuid.UUID]int32)
					}
					in.spitOwners[it.ownerUUID] = 0
				}
			}
		}
	}
	s.unlockTick(&s.arrowsMu)
	if flying {
		in.boatsByWorld, in.boatsByID, in.boatRoots = s.boatSnapshotsNear(reaches)
		in.projectileTargetSnapshots = s.readProjectileTargetSnapshots(reach)
	}
	s.readLivingOwners(in.spitOwners)
}

func (in *thrownTickInputs) world(w *world.World) *thrownWorld {
	tw := in.worlds[w]
	if tw == nil {
		tw = &thrownWorld{}
		in.worlds[w] = tw
	}
	return tw
}

func (in *thrownTickInputs) stepWorld(s *Server, w *world.World) *thrownWorld {
	tw := in.world(w)
	if tw.dim != nil {
		return tw
	}
	tw.dim = s.dimensionOfWorld(w)
	tw.bodies = arrowBodies{mobs: make(map[int32]*entity.Mob), clients: make(map[int32]*client, len(tw.watchers))}
	tw.index = make(map[int32]int, len(tw.watchers))
	tw.targets = make([]entity.ArrowTarget, 0, len(tw.watchers))
	for _, w := range tw.watchers {
		target := w.c.projectileTarget(w.pos, w.unhittable)
		target.RootVehicle = in.boatRoots[w.c.player.EntityID]
		tw.index[w.c.player.EntityID] = len(tw.targets)
		tw.targets = append(tw.targets, target)
		tw.bodies.clients[w.c.player.EntityID] = w.c
	}
	tw.frames = make(map[int32]entitySliver, len(in.frames[w]))
	for _, f := range in.frames[w] {
		tw.frames[f.id] = f
	}
	tw.knots = make(map[int32]bool, len(in.knots[w]))
	for _, k := range in.knots[w] {
		tw.knots[k.id] = true
	}
	return tw
}

func (in *thrownTickInputs) clientByUUID(id uuid.UUID) *client {
	if in.byUUID == nil {
		in.byUUID = make(map[uuid.UUID]*client, len(in.clients))
		for _, c := range in.clients {
			if c.player != nil {
				in.byUUID[c.player.UUID] = c
			}
		}
	}
	return in.byUUID[id]
}

func (s *Server) crossThrownPortalsLocked(fx *thrownEffects, gate entityGate) {
	portalAlive := s.thrown[:0]
	for _, it := range s.thrown {
		if it.throwable.Dead {
			thrownTracker.unfile(it)
			continue
		}
		if thrownTracker.portalStep(s, gate, it, projectileCooldownTicks, &fx.gateways, &fx.travels) {
			continue
		}
		portalAlive = append(portalAlive, it)
	}
	s.thrown = portalAlive
}

func (s *Server) stepThrown(fx *thrownEffects, in *thrownTickInputs, it *thrownEntity) bool {
	t := it.throwable
	if t.Kind == entity.ThrownEnderPearl {
		if owner := in.clientByUUID(it.ownerUUID); owner != nil && owner.player.Vitals().Dead &&
			it.w.BoolRule(world.RuleEnderPearlsVanishOnDeath) {
			return fx.vanish(it)
		}
	}
	if (t.Kind.IsWindCharge() || t.Kind.IsFireball()) &&
		!it.w.ChunkLoadedAt(int32(math.Floor(t.X)), int32(math.Floor(t.Z))) {
		return fx.vanish(it)
	}
	if t.Kind == entity.ThrownShulkerBullet && it.w.Difficulty() == rules.DifficultyPeaceful {
		return fx.vanish(it)
	}
	tw := in.stepWorld(s, it.w)
	in.targets = nil

	fromX, fromY, fromZ := t.X, t.Y, t.Z
	it.queue(&fx.shots, it.w, t.X, t.Y, t.Z, it.ownerUUID)
	var before entity.Thrown
	var rollMark uint64
	asking := s.hitListening()
	if asking {
		before = *t
		rollMark = t.RandSrc.Mark()
	}
	if it.riding() {
		t.VX, t.VY, t.VZ = 0, 0, 0
	}
	raw := t.StepGather(it.w, func(*entity.Thrown) (*entity.ArrowTarget, []entity.ArrowTarget) {
		owner := s.gatherTargets(in, it, tw)
		return owner, in.targets
	})
	if asking {
		if ask, held := s.thrownHitAskOf(it, &tw.bodies, before.HitAllowed, raw); held {
			*t = before
			t.RandSrc.Rewind(rollMark)
			fx.hitAsks = append(fx.hitAsks, ask)
			return true
		}
		t.HitAllowed = 0
	}
	events := fx.takeBubbles(it.w, raw)
	fx.watchThrown(it, tw.watchers, tw.nearby)
	if t.Kind.IsWindCharge() && !t.Dead && t.Y > float64(it.w.MinY()+it.w.Height())+windChargeCullAbove {
		t.Dead = true
	}
	for _, ev := range events {
		switch ev.Kind {
		case entity.ThrownBreak:
			if ev.Target.EntityID != 0 {
				fx.bodyLandings = append(fx.bodyLandings, projectileLanding{w: it.w, x: ev.X, y: ev.Y, z: ev.Z, ownerUUID: it.ownerUUID})
				continue
			}
			fx.blockLandings = append(fx.blockLandings, thrownLanding{it.w, ev.BlockHit, it.ownerUUID})
			if asking && !ev.BlockHit.Border {
				fx.blockHits = append(fx.blockHits, arrowBlockHit{id: it.uuid, w: it.w, hit: ev.BlockHit, x: ev.X, y: ev.Y, z: ev.Z})
			}
			if !ev.BlockHit.Border && isTargetBlock(ev.BlockHit.State) {
				fx.targetHits = append(fx.targetHits, targetBlockHit{w: it.w, block: ev.BlockHit, ownerID: t.OwnerID})
			}
			if !ev.BlockHit.Border && isProjectileHitBlock(ev.BlockHit.State) {
				ownerMode := int32(protocol.GameModeSurvival)
				if c := tw.bodies.clients[t.OwnerID]; c != nil {
					ownerMode = c.player.GameMode()
				}
				fx.projectileHits = append(fx.projectileHits, projectileBlockHit{w: it.w, block: ev.BlockHit, fire: t.Kind.Burns() || t.FireTicks > 0,
					entityType: t.Kind.EntityType(), ownerMob: tw.bodies.mobs[t.OwnerID] != nil,
					ownerID: t.OwnerID, ownerUUID: it.ownerUUID, ownerMode: ownerMode})
			}
		case entity.ThrownHitTarget:
			s.thrownHitTarget(fx, in, tw, it, ev)
			fx.bodyLandings = append(fx.bodyLandings, projectileLanding{w: it.w, x: ev.X, y: ev.Y, z: ev.Z, ownerUUID: it.ownerUUID})
		case entity.ThrownDeflected:
			if d, ok := deflectedBy(it.w, tw.bodies.mobs[ev.Target.EntityID]); ok {
				fx.deflects = append(fx.deflects, d)
			}
		case entity.ThrownBurnedUp:
			strike := it.strikeBullet()
			strike.x, strike.y, strike.z = ev.X, ev.Y, ev.Z
			fx.fireballs.strikes = append(fx.fireballs.strikes, strike)
		case entity.ThrownExtinguished:
			fx.fizzles = append(fx.fizzles, burnSpot{it.w, ev.X, ev.Y, ev.Z})
		case entity.ThrownSplashed:
			fx.splashes = append(fx.splashes, projectileSplash{w: it.w, x: ev.X, y: ev.Y, z: ev.Z,
				volume: ev.Volume, pitch: ev.Pitch, silent: t.Silent, owner: it.ownerUUID})
		}
	}
	if !t.Dead {
		// Move the pearl's chunk hold after releasing the entity locks.
		if t.Kind == entity.ThrownEnderPearl {
			fx.pearlHolds = append(fx.pearlHolds, it)
		}
		return true
	}
	s.recordImpact(it.w, thrownTracker.box(it), false)
	s.endThrown(fx, in, tw, it, events, fromX, fromY, fromZ)
	return false
}

func (s *Server) gatherTargets(in *thrownTickInputs, it *thrownEntity, tw *thrownWorld) (owner *entity.ArrowTarget) {
	t := it.throwable
	box := thrownReachBox(t)
	targets, ownerAt := in.mobTargets(in.buf[:0], s, it, tw, &box)
	if ownerAt < 0 {
		if i, ok := tw.index[t.OwnerID]; ok {
			ownerAt = len(targets) + i
		}
	}
	targets = append(targets, tw.targets...)
	near := func(from []entity.ArrowTarget) {
		for i := range from {
			if meetsBox(&from[i], &box) {
				targets = append(targets, from[i])
			}
		}
	}
	sliver := func(sl *entitySliver, typ int32) {
		target := entity.ArrowTarget{EntityID: sl.id, Type: typ,
			MinX: sl.minX, MinY: sl.minY, MinZ: sl.minZ, MaxX: sl.maxX, MaxY: sl.maxY, MaxZ: sl.maxZ}
		if meetsBox(&target, &box) {
			targets = append(targets, target)
		}
	}
	for i := range in.paintings.byWorld[it.w] {
		sliver(&in.paintings.byWorld[it.w][i], protocol.EntityTypePainting)
	}
	for i := range in.frames[it.w] {
		sliver(&in.frames[it.w][i], in.frames[it.w][i].typ)
	}
	near(in.boatsByWorld[it.w])
	near(in.cushions[it.w])
	near(in.blocklike[it.w])
	near(in.stands[it.w])
	if !t.Kind.IsWindCharge() {
		near(in.crystals[it.w])
	}
	for _, p := range in.projectiles[it.w] {
		if meetsBox(&p, &box) && t.CanHitProjectile(p) {
			targets = append(targets, p)
		}
	}
	near(in.mannequins.byWorld[it.w])
	for i := range in.knots[it.w] {
		sliver(&in.knots[it.w][i], protocol.EntityTypeLeashKnot)
	}
	in.buf, in.targets = targets, targets
	if ownerAt >= 0 {
		owner = &targets[ownerAt]
	}
	return owner
}

// Refile a pushed target under mobsMu before querying the chunk index again.
func (in *thrownTickInputs) mobTargets(targets []entity.ArrowTarget, s *Server, it *thrownEntity, tw *thrownWorld, box *[6]float64) (_ []entity.ArrowTarget, ownerAt int) {
	if len(tw.dim.mobs.herd) == 0 {
		return targets, -1
	}
	t := it.throwable
	area, indexed := smallChunkArea(box)
	minSection, maxSection := math.Floor((box[1]-4)/16), math.Floor(box[4]/16)
	in.mobsNear = in.mobsNear[:0]
	tw.dim.mobs.mobsInArea(area, indexed, func(m *entity.Mob) bool {
		if section := math.Floor(math.Floor(m.Y) / 16); section < minSection || section > maxSection {
			return true
		}
		minX, minY, minZ, maxX, maxY, maxZ := m.BlastBox()
		if maxX < box[0] || minX > box[3] || maxZ < box[2] || minZ > box[5] || maxY < box[1] || minY > box[4] {
			return true
		}
		in.mobsNear = append(in.mobsNear, m)
		return true
	})
	for _, id := range [...]int32{t.OwnerID, t.BulletTargetID()} {
		if ent := s.mobByEntityIDLocked(it.w, id); ent != nil && !slices.Contains(in.mobsNear, ent.mob) {
			in.mobsNear = append(in.mobsNear, ent.mob)
		}
	}
	if root := in.boatRoots[t.OwnerID]; root != 0 && t.OwnerID != 0 && !t.LeftOwner {
		for id, r := range in.boatRoots {
			if ent := s.mobByEntityIDLocked(it.w, id); r == root && ent != nil && !slices.Contains(in.mobsNear, ent.mob) {
				in.mobsNear = append(in.mobsNear, ent.mob)
			}
		}
	}
	for _, m := range tw.dim.mobs.dragonBodies {
		if !slices.Contains(in.mobsNear, m) {
			in.mobsNear = append(in.mobsNear, m)
		}
	}
	slices.SortFunc(in.mobsNear, func(a, b *entity.Mob) int { return cmp.Compare(a.ID, b.ID) })
	ownerAt = -1
	base := len(targets)
	for _, m := range in.mobsNear {
		start := len(targets)
		if m.ID == t.OwnerID && ownerAt < 0 {
			ownerAt = start - base
		}
		targets = entity.MobProjectileTargets(targets, m, mobEntityType(m.Type), in.boatRoots[m.ID])
		for _, target := range targets[start:] {
			tw.bodies.mobs[target.EntityID] = m
		}
	}
	return targets, ownerAt
}

func (fx *thrownEffects) watchThrown(it *thrownEntity, watchers []thrownWatcher, near *nearbyPlayers) {
	t := it.throwable
	gate := t.TickCount%t.Kind.Size().UpdateInterval == 0
	fire := t.FireFlag || it.look.visualFire
	fireTurned := fire != it.toldFire
	it.toldFire = fire
	told := !t.Dead && (it.firstPass || gate || fireTurned)
	if gate {
		it.teleported = false // the gate's own Teleport Entity tells it
	}
	body := thrownTracker.body(it)
	from := len(fx.tellTo)
	for _, i := range body.watchers(near) {
		w := watchers[i]
		if w.c.theWorld() != it.w {
			continue // crossed to another dimension since the snapshot
		}
		if _, seen := body.settle(w.c, w.pos.X, w.pos.Z, w.chunkRadius, &fx.track); seen && told {
			fx.tellTo = append(fx.tellTo, w.c)
		}
	}
	if len(fx.tellTo) > from {
		tell := thrownTell{from: from, to: len(fx.tellTo)}
		if it.firstPass {
			tell.data[0], tell.data[1] = thrownZeroDeltaPayload(it), thrownMetadataPayload(it, false)
		} else if fireTurned {
			tell.data[1] = thrownFlagsPayload(it)
		}
		if gate {
			tell.data[2], tell.data[3] = entityVelocityPayload(t.ID, t.VX, t.VY, t.VZ), thrownTeleportPayload(t)
			if t.Kind.IsFireball() || t.Kind.IsWindCharge() {
				tell.power = projectilePowerPayload(t.ID, t.ProjectilePower())
			}
		}
		fx.tells = append(fx.tells, tell)
	}
	it.firstPass = false
}

func (s *Server) thrownHitTarget(fx *thrownEffects, in *thrownTickInputs, tw *thrownWorld, it *thrownEntity, ev entity.ThrownEvent) {
	t := it.throwable
	if registry.EntityType(ev.Target.Type).InTag(registry.EntityTypeTagIDRedirectableProjectile) {
		fx.redirects = append(fx.redirects, s.redirectByHitLocked(it.w, ev.Target.EntityID, &tw.bodies, t.OwnerID, it.ownerUUID))
		return
	}
	if t.Kind == entity.ThrownDragonFireball {
		return
	}
	var spitOwner entity.HurtSource
	if t.Kind == entity.ThrownLlamaSpit {
		spitOwner = s.spitOwner(in, tw.dim, it.ownerUUID)
		t.OwnerID = spitOwner.ID
		if t.OwnerID == 0 {
			return
		}
	}
	mobs, clients := tw.bodies.mobs, tw.bodies.clients
	ownerMob := mobs[t.OwnerID] != nil
	switch target := ev.Target; {
	case mobs[target.EntityID] != nil:
		shooter := spitOwner
		if t.Kind != entity.ThrownLlamaSpit {
			shooter = tw.bodies.hurtSource(t.OwnerID)
		}
		s.thrownHurtMob(fx, tw, it, mobs[target.EntityID], ev, shooter)
	case clients[target.EntityID] != nil && t.Kind.IsFireball():
		fx.fireballs.playerHits = append(fx.fireballs.playerHits, fireballPlayerHit{
			victim: clients[target.EntityID], kind: t.Kind, ownerID: t.OwnerID,
			ownerLiving: ownerMob || clients[t.OwnerID] != nil, ownerMob: ownerMob,
			id: t.ID, uuid: it.uuid, custom: it.custom, x: ev.X, y: ev.Y, z: ev.Z, vx: t.VX, vz: t.VZ, heal: skullHealOf(tw, it),
		})
	case clients[target.EntityID] != nil && t.Kind == entity.ThrownLlamaSpit:
		fx.fireballs.spitHits = append(fx.fireballs.spitHits, bulletPlayerHit{
			victim: clients[target.EntityID], ownerID: t.OwnerID, ownerMob: !spitOwner.Player,
			id: t.ID, uuid: it.uuid, custom: it.custom, x: ev.X, y: ev.Y, z: ev.Z, vx: t.VX, vz: t.VZ,
		})
	case clients[target.EntityID] != nil && t.Kind == entity.ThrownShulkerBullet:
		fx.fireballs.bulletHits = append(fx.fireballs.bulletHits, bulletPlayerHit{
			victim: clients[target.EntityID], ownerID: t.OwnerID, ownerMob: ownerMob,
			id: t.ID, uuid: it.uuid, custom: it.custom, x: ev.X, y: ev.Y, z: ev.Z, vx: t.VX, vz: t.VZ,
		})
	case clients[target.EntityID] != nil && t.Kind.IsWindCharge():
		fx.ownerHurts = markOwnerHurt(fx.ownerHurts, clients, t.OwnerID, target.EntityID)
		fx.windPlayerHits = append(fx.windPlayerHits, windPlayerHit{
			victim: clients[target.EntityID], ownerID: t.OwnerID, ownerMob: ownerMob,
			id: t.ID, uuid: it.uuid, custom: it.custom, kind: t.Kind, x: ev.X, y: ev.Y, z: ev.Z, damage: ev.Damage, vx: t.VX, vz: t.VZ,
		})
	case target.Type == protocol.EntityTypeShulkerBullet:
		if b := s.bulletByIDLocked(it.w, target.EntityID); b != nil && b != it {
			fx.fireballs.strikes = append(fx.fireballs.strikes, b.strikeBullet())
		}
	case target.Type == protocol.EntityTypeEndCrystal:
		hit := crystalProjectileHit{w: it.w, crystalID: target.EntityID, ownerID: t.OwnerID, ownerUUID: it.ownerUUID}
		if t.Kind.IsFireball() {
			_, hit.damageType = entity.FireballDamage(t.Kind, t.OwnerID != 0, ownerMob || clients[t.OwnerID] != nil)
		}
		fx.crystalHits = append(fx.crystalHits, hit)
	case target.Type == protocol.EntityTypeCushion:
		fx.cushionHits = append(fx.cushionHits, cushionProjectileHit{w: it.w, id: target.EntityID,
			shooter: clients[t.OwnerID], mob: ownerMob})
	case target.Type == protocol.EntityTypeArmorStand:
		var damageType registry.DamageType
		switch {
		case t.Kind.IsFireball(): // the dragon's returned above
			_, damageType = entity.FireballDamage(t.Kind, t.OwnerID != 0, ownerMob || clients[t.OwnerID] != nil)
		case t.Kind.IsWindCharge():
			damageType = rules.DamageTypeWindCharge
		}
		if !damageType.InTag(registry.DamageTypeTagIDAlwaysKillsArmorStands) {
			break
		}
		owner := clients[t.OwnerID]
		hit := thrownStandHit{w: it.w, standID: target.EntityID, damageType: damageType,
			dropless: creativeClient(owner), mob: ownerMob,
			noBuild: owner != nil && !rules.ModeMayBuild(owner.player.GameMode())}
		if damageType == rules.DamageTypeWitherSkull {
			hit.heal = skullHealOf(tw, it)
		}
		fx.standHits = append(fx.standHits, hit)
	case in.paintings.byIDWorld[it.w][target.EntityID]:
		fx.paintingHits = append(fx.paintingHits, paintingHit{w: it.w, paintingID: target.EntityID,
			dropless: creativeClient(clients[t.OwnerID]), mob: ownerMob})
	case tw.frames[target.EntityID].id != 0:
		dropless := creativeClient(clients[t.OwnerID])
		if tw.frames[target.EntityID].fixed && !dropless {
			break
		}
		fx.frameHits = append(fx.frameHits, arrowFrameHit{w: it.w, frameID: target.EntityID, dropless: dropless, mob: ownerMob})
	case in.mannequins.byID[target.EntityID] != nil:
		if t.Kind.IsPotion() || t.Kind == entity.ThrownExperienceBottle {
			break
		}
		fx.mannequinHits = append(fx.mannequinHits, thrownMannequinHitOf(tw, it, in.mannequins.byID[target.EntityID], ev, ownerMob))
	case tw.knots[target.EntityID]:
		fx.knotHits = append(fx.knotHits, arrowKnotHit{w: it.w, knotID: target.EntityID, mob: ownerMob,
			creative: creativeClient(clients[t.OwnerID])})
	case in.boatsByID[target.EntityID]:
		fx.boatHits = append(fx.boatHits, boatProjectileBlow{w: it.w, boatID: target.EntityID, damage: ev.Damage,
			dropless: creativeClient(clients[t.OwnerID])})
	}
}

func (s *Server) thrownHurtMob(fx *thrownEffects, tw *thrownWorld, it *thrownEntity, m *entity.Mob, ev entity.ThrownEvent, shooter entity.HurtSource) {
	if m.Type == entity.TypeEnderDragon {
		m.AimDragonPart(int(ev.Target.EntityID - m.ID - 1))
		defer m.AimDragonPart(entity.DragonBody)
	}
	t := it.throwable
	clients := tw.bodies.clients
	from := shooterHitSource(t.OwnerID, &tw.bodies, m)
	damageType := rules.DamageTypeThrown
	var hurt entity.HurtResult
	oldVX, oldVY, oldVZ, oldImpulse := m.VX, m.VY, m.VZ, m.Impulse
	healthBefore := m.Health
	switch {
	case t.Kind.IsFireball():
		hurt, damageType = s.fireballHitMob(&fx.fireballs, tw.dim, it, m, shooter, from)
	case t.Kind == entity.ThrownLlamaSpit:
		damageType = rules.DamageTypeSpit
		hurt = m.HurtVia(entity.LlamaSpitDamage, damageType, shooter, uuid.Nil, -t.VX, -t.VZ, from)
	case t.Kind == entity.ThrownShulkerBullet:
		damageType = rules.DamageTypeMobProjectile
		hurt = s.bulletHitMob(&fx.fireballs, tw.dim, it, m, shooter, from)
	case t.Kind.IsWindCharge():
		fx.ownerHurts = markOwnerHurt(fx.ownerHurts, clients, t.OwnerID, m.ID)
		damageType = rules.DamageTypeWindCharge
		hurt = m.HurtByWindCharge(ev.Damage, t.VX, t.VZ, shooter, from)
	default:
		hurt = m.HurtVia(ev.Damage, rules.DamageTypeThrown, shooter, uuid.Nil, -t.VX, -t.VZ, from)
	}
	if !hurt.BodyHurt && !hurt.Accepted {
		return
	}
	if t.Kind == entity.ThrownWitherSkull && !m.Alive() {
		fx.skullHeals = append(fx.skullHeals, skullHealOf(tw, it))
	}
	hit := thrownMobHitOf(tw.dim, it, m, damageType, hurt, ev.Damage > 0)
	if hurt.Accepted && shooter.Player {
		hit.award, hit.direct = true, registry.EntityType(t.Kind.EntityType()).Name()
		hit.dealt, hit.taken = ev.Damage, healthBefore-m.Health
	}
	var pusher plugin.Entity = pluginEntity{host: s.pluginAdapter, id: it.uuid}
	if t.Kind.IsWindCharge() {
		pusher = pluginRemoved{host: s.pluginAdapter, id: it.uuid, typ: registry.EntityType(t.Kind.EntityType()),
			at: plugin.Location{World: pluginWorld{srv: s, dim: tw.dim, host: s.pluginAdapter}, Pos: plugin.Vec3{X: t.X, Y: t.Y, Z: t.Z}}}
	}
	hit.kb = s.holdMobKnockbackBy(tw.dim.mobs.book[m], pusher, oldVX, oldVY, oldVZ, oldImpulse)
	fx.mobHits = append(fx.mobHits, hit)
}

func thrownMobHitOf(dim *dimension, it *thrownEntity, m *entity.Mob, damageType registry.DamageType, hurt entity.HurtResult, damaged bool) thrownMobHit {
	return bodyMobHitOf(dim, it.w, it.throwable.OwnerID, it.throwable.ID, m, damageType, hurt, damaged)
}

func bodyMobHitOf(dim *dimension, w *world.World, ownerID, bodyID int32, m *entity.Mob, damageType registry.DamageType, hurt entity.HurtResult, damaged bool) thrownMobHit {
	causeID := causeEntityID(&damageCause{entityID: ownerID})
	if ownerID == 0 {
		causeID = 0
	}
	hit := thrownMobHit{
		damageType: damageType, w: w, victimID: m.ID, kind: m.Type,
		sound: mobSound(m, true), volume: m.SoundVolume(), pitch: m.VoicePitch(), silent: m.Silent,
		causeID:  causeID,
		directID: causeEntityID(&damageCause{entityID: bodyID}),
		x:        m.X, y: m.Y, z: m.Z, vx: m.VX, vy: m.VY, vz: m.VZ,
		hurt: hurt,
	}
	if ent := dim.mobs.book[m]; ent != nil {
		hit.watchers = trackedWatchers(ent.tracked)
		if damaged {
			hit.health = ent.syncHealth()
		}
	}
	return hit
}

func (s *Server) endThrown(fx *thrownEffects, in *thrownTickInputs, tw *thrownWorld, it *thrownEntity,
	events []entity.ThrownEvent, fromX, fromY, fromZ float64) {
	t := it.throwable
	switch t.Kind {
	case entity.ThrownEnderPearl:
		land := pearlLanding{w: it.w, id: t.ID, it: it, x: fromX, y: fromY, z: fromZ,
			owner: in.clientByUUID(it.ownerUUID), endermite: t.Rand.Float32() < enderPearlEndermiteChance}
		for _, watch := range tw.watchers {
			if _, told := it.tracked.get(watch.c); told {
				land.seenBy = append(land.seenBy, watch.c)
			}
		}
		fx.landings = append(fx.landings, land)
	case entity.ThrownDragonFireball, entity.ThrownSmallFireball, entity.ThrownLargeFireball, entity.ThrownWitherSkull, entity.ThrownShulkerBullet, entity.ThrownLlamaSpit:
		for _, ev := range events {
			if ev.Kind == entity.ThrownBurnedUp {
				return // the strike already told the removal
			}
		}
		land := fireballLanding{tags: it.tags.Values(), silent: t.Silent, w: it.w, id: t.ID, kind: t.Kind,
			ownerID: t.OwnerID, ownerUUID: it.ownerUUID, uuid: it.uuid, custom: it.custom, ownerMob: tw.bodies.mobs[t.OwnerID] != nil,
			ownerPlayer: shooterIsPlayer(t.OwnerID, tw.bodies.clients),
			power:       t.ExplosionPower, dangerous: t.Dangerous, rng: t.Rand, x: t.X, y: t.Y, z: t.Z}
		for _, ev := range events {
			if ev.Kind == entity.ThrownBreak {
				land.block, land.onBlock = ev.BlockHit, true
			}
		}
		if t.Kind == entity.ThrownDragonFireball {
			land.cloudX, land.cloudY, land.cloudZ = t.X, t.Y, t.Z
			for _, target := range in.targets {
				if tw.bodies.mobs[target.EntityID] == nil && tw.bodies.clients[target.EntityID] == nil &&
					in.mannequins.byID[target.EntityID] == nil && target.Type != protocol.EntityTypeArmorStand {
					continue
				}
				x, y, z := (target.MinX+target.MaxX)/2, target.MinY, (target.MinZ+target.MaxZ)/2
				if m := tw.bodies.mobs[target.EntityID]; m != nil {
					x, y, z = m.X, m.Y, m.Z
				}
				if target.MaxX <= t.X-4.5 || target.MinX >= t.X+4.5 || target.MaxY <= t.Y-2 || target.MinY >= t.Y+3 || target.MaxZ <= t.Z-4.5 || target.MinZ >= t.Z+4.5 {
					continue
				}
				if (x-t.X)*(x-t.X)+(y-t.Y)*(y-t.Y)+(z-t.Z)*(z-t.Z) < 16 {
					land.cloudX, land.cloudY, land.cloudZ = x, y, z
					break
				}
			}
		}
		fx.fireballs.landings = append(fx.fireballs.landings, land)
	case entity.ThrownWindCharge, entity.ThrownBreezeWindCharge:
		burst := windBurst{w: it.w, id: t.ID, uuid: it.uuid, custom: it.custom, ownerID: t.OwnerID, ownerUUID: it.ownerUUID, rng: t.Rand, x: t.X, y: t.Y, z: t.Z}
		burst.radius = windChargeRadius
		if t.Kind == entity.ThrownBreezeWindCharge {
			burst.radius, burst.breeze = 3, true
		}
		for _, ev := range events {
			burst.x, burst.y, burst.z = ev.X, ev.Y, ev.Z
			if ev.Kind == entity.ThrownBreak {
				dx, dy, dz := faceStep(ev.BlockHit.Face)
				burst.x += float64(dx) * windChargeFaceOffset
				burst.y += float64(dy) * windChargeFaceOffset
				burst.z += float64(dz) * windChargeFaceOffset
			}
		}
		fx.windBursts = append(fx.windBursts, burst)
	default:
		br := s.thrownBreakOf(in, tw, it, events)
		fx.breaks = append(fx.breaks, br)
	}
}

func (s *Server) thrownBreakOf(in *thrownTickInputs, tw *thrownWorld, it *thrownEntity, events []entity.ThrownEvent) thrownBreak {
	t := it.throwable
	br := thrownBreak{w: it.w, id: t.ID, uuid: it.uuid, kind: t.Kind, x: t.X, y: t.Y, z: t.Z, variant: it.variant, yaw: t.Yaw, silent: t.Silent, owner: it.ownerUUID}
	var struck entity.ArrowTarget
	for _, ev := range events {
		br.x, br.y, br.z = ev.X, ev.Y, ev.Z
		struck = ev.Target
		br.chicks = ev.Chicks
		if ev.Kind == entity.ThrownBreak {
			br.blockHit, br.onBlock = ev.BlockHit, ev.Target.EntityID == 0
		}
	}
	if br.kind.IsPotion() {
		br.potion = s.potionBreakOf(it, tw.dim, tw.bodies.mobs, tw.bodies.clients, in.targets, in.mannequins.byID)
		shl := br.potion
		shl.cloudX, shl.cloudY, shl.cloudZ = br.x, br.y, br.z
		if br.kind == entity.ThrownLingeringPotion && struck.EntityID != 0 {
			shl.cloudX, shl.cloudY, shl.cloudZ = (struck.MinX+struck.MaxX)/2, struck.MinY, (struck.MinZ+struck.MaxZ)/2
			if m := tw.bodies.mobs[struck.EntityID]; m != nil {
				shl.cloudX, shl.cloudY, shl.cloudZ = m.X, m.Y, m.Z
			} else if c := tw.bodies.clients[struck.EntityID]; c != nil {
				pos := c.player.Position()
				shl.cloudX, shl.cloudY, shl.cloudZ = pos.X, pos.Y, pos.Z
			}
		}
	}
	if br.kind == entity.ThrownExperienceBottle {
		br.xp = 3 + t.Rand.Intn(5) + t.Rand.Intn(5)
		br.dirX, br.dirY, br.dirZ = -t.VX, -t.VY, -t.VZ
		if br.onBlock {
			dx, dy, dz := faceStep(br.blockHit.Face)
			br.dirX, br.dirY, br.dirZ = float64(dx), float64(dy), float64(dz)
		}
	}
	return br
}
