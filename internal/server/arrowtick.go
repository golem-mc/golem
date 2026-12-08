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
	"github.com/golem-mc/golem/registry"
)

// Read before taking the arrow and mob locks, and apply deferred effects after releasing both.
func (s *Server) tickArrows() {
	s.lockTick(&s.arrowsMu)
	loaded := len(s.arrows) > 0
	s.unlockTick(&s.arrowsMu)
	if !loaded {
		return
	}
	in := newArrowTickInputs()
	gate := s.newEntityGate()
	s.readArrowTickInputs(&in, gate)
	in.nearby = nearbyWorlds(in.watchers, func(w arrowWatcher) trackingWatcher {
		return trackingWatcher{c: w.c, x: w.pos.X, z: w.pos.Z, chunkRadius: w.chunkRadius}
	})
	defer releaseNearbyWorlds(in.nearby)
	var fx arrowEffects
	removals := make(map[*world.World][]int32)

	var held []*arrowEntity
	defer func() { arrowTracker.dormantPass(s, held) }()
	s.lockTick(&s.arrowsMu)
	s.lockTick(&s.mobsMu)
	flying := s.crossArrowPortalsLocked(&fx, gate)
	var hv arrowHangingView
	if flying {
		hv = newArrowHangingView()
		s.readArrowHanging(&hv, in.reach)
	}
	alive := s.arrows[:0]
	var scratch arrowTargetScratch
	for _, it := range s.arrows {
		if it.arrow.Dead {
			arrowTracker.unfile(it)
			continue // hit, picked up, or expired before this tick
		}
		if it.spawning || !gate.ticks(it.w, it.arrow.X, it.arrow.Z) {
			held = append(held, it)
			alive = append(alive, it)
			continue
		}
		s.stepArrow(&fx, &in, &hv, &scratch, it)
		if it.arrow.Dead {
			removals[it.w] = append(removals[it.w], it.arrow.ID)
			s.entityDestroyed(it.uuid)
			arrowTracker.unfile(it)
		} else {
			alive = append(alive, it)
		}
	}
	s.arrows = alive
	protection := s.takeMobProtection()
	s.unlockTick(&s.mobsMu)
	s.unlockTick(&s.arrowsMu)

	fx.apply(s, removals)
	protection.tell()
	s.resolveHitAsks(fx.hitAsks)
	s.fireBlockHits(fx.blockHits)
}

type arrowWatcher struct {
	c           *client
	pos         player.Position
	dims        rules.PlayerDimensions
	chunkRadius int32
	creative    bool
}

type arrowTickInputs struct {
	watchers map[*world.World][]arrowWatcher
	nearby   map[*world.World]*nearbyPlayers

	boatsByWorld map[*world.World][]entity.ArrowTarget
	boatsByID    map[int32]bool
	boatRoots    map[int32]int32

	standsByWorld map[*world.World][]entity.ArrowTarget
	mannequins    mannequinTargetSnapshot

	crystalsByWorld map[*world.World][]entity.ArrowTarget

	reach *thrownReach

	cushionsByWorld map[*world.World][]entity.ArrowTarget

	blocklikeByWorld map[*world.World][]entity.ArrowTarget

	worldTargets map[*world.World]*arrowWorldTargets
	spareByOwner map[int32][]int32
}

type arrowWorldTargets struct {
	targets             []entity.ArrowTarget // players, then mannequins
	index               map[int32]int
	clients             map[int32]*client
	mobHeights          map[world.ChunkPos][2]float64
	hasNonLivingTargets bool
}

type arrowTargetScratch struct {
	targets []entity.ArrowTarget
	mobs    []*entity.Mob
	byID    map[int32]*entity.Mob
}

func newArrowTickInputs() arrowTickInputs {
	return arrowTickInputs{watchers: make(map[*world.World][]arrowWatcher)}
}

func (s *Server) readArrowTickInputs(in *arrowTickInputs, gate entityGate) {
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()

	for _, c := range clients {
		if c.player == nil {
			continue
		}
		pos := c.player.Position()
		mode := c.player.GameMode()
		in.watchers[c.theWorld()] = append(in.watchers[c.theWorld()], arrowWatcher{
			c:           c,
			pos:         pos,
			dims:        c.dims(c.player.Appearance().Pose),
			chunkRadius: c.chunkRadius(),
			creative:    mode == protocol.GameModeCreative,
		})
	}
	s.lockTick(&s.arrowsMu)
	in.reach = s.arrowReachLocked(gate)
	s.unlockTick(&s.arrowsMu)
	if in.reach.all() || len(in.reach.chunks) != 0 {
		in.boatsByWorld, in.boatsByID, in.boatRoots = s.boatSnapshots(in.reach)
		in.standsByWorld = s.armorStandSnapshots(in.reach)
		in.mannequins = s.mannequinTargets(in.reach)
		in.crystalsByWorld = s.endCrystalSnapshots(in.reach)
		in.cushionsByWorld = s.cushionSnapshots(in.reach)
		in.blocklikeByWorld = s.blocklikeSnapshots(in.reach)
	}
	in.spareByOwner = s.teamSpares(clients)
}

// The caller holds the arrow lock.
func (s *Server) arrowReachLocked(gate entityGate) *thrownReach {
	var b reachBuilder
	for _, it := range s.arrows {
		a := it.arrow
		if a.Dead || it.spawning || !gate.ticks(it.w, a.X, a.Z) {
			continue
		}
		if a.InGround {
			if a.Loyalty > 0 {
				return &thrownReach{whole: true}
			}
			continue
		}
		minX, minY, minZ, maxX, maxY, maxZ := a.SweptBox()
		box := [6]float64{minX, minY, minZ, maxX, maxY, maxZ}
		b.add(it.w, &box)
	}
	return b.reach()
}

func (s *Server) teamSpares(clients []*client) map[int32][]int32 {
	teams := s.scoreboard.MemberTeams()
	if teams == nil {
		return nil
	}
	members := make(map[string][]int32)
	for _, c := range clients {
		if c.player == nil {
			continue
		}
		if name, ok := teams[c.player.Name]; ok {
			members[name] = append(members[name], c.player.EntityID)
		}
	}
	var out map[int32][]int32
	for name, ids := range members {
		if t, ok := s.scoreboard.Team(name); !ok || t.FriendlyFire {
			continue
		}
		if out == nil {
			out = make(map[int32][]int32)
		}
		for _, id := range ids {
			out[id] = ids
		}
	}
	return out
}

func (s *Server) crossArrowPortalsLocked(fx *arrowEffects, gate entityGate) (flying bool) {
	portalAlive := s.arrows[:0]
	for _, it := range s.arrows {
		if it.arrow.Dead {
			arrowTracker.unfile(it)
			continue
		}
		if it.spawning || it.riding() {
			portalAlive = append(portalAlive, it)
			continue
		}
		if arrowTracker.portalStep(s, gate, it, projectileCooldownTicks, &fx.gateways, &fx.travels) {
			continue
		}
		portalAlive = append(portalAlive, it)
		flying = flying || !it.arrow.InGround
	}
	s.arrows = portalAlive
	return flying
}

type arrowHangingView struct {
	frames    map[*world.World][]entitySliver
	frameByID map[*world.World]map[int32]*entitySliver
	paintings paintingSnapshot
	knots     map[*world.World][]entitySliver
	knotByID  map[*world.World]map[int32]bool

	projectiles map[*world.World][]entity.ArrowTarget
}

func newArrowHangingView() arrowHangingView {
	return arrowHangingView{
		frames:    make(map[*world.World][]entitySliver),
		frameByID: make(map[*world.World]map[int32]*entitySliver),
		knots:     make(map[*world.World][]entitySliver),
		knotByID:  make(map[*world.World]map[int32]bool),
	}
}

// The caller holds the arrow and mob locks.
func (s *Server) readArrowHanging(hv *arrowHangingView, reach *thrownReach) {
	s.lockTick(&s.paintingsMu)
	hv.paintings = s.snapshotPaintingsLocked(reach)
	s.lockTick(&s.framesMu)
	hv.frames = s.snapshotFramesLocked(reach)
	for w, slivers := range hv.frames {
		byID := make(map[int32]*entitySliver, len(slivers))
		for i := range slivers {
			byID[slivers[i].id] = &slivers[i]
		}
		hv.frameByID[w] = byID
	}
	s.unlockTick(&s.framesMu)
	s.unlockTick(&s.paintingsMu)
	s.lockTick(&s.knotsMu)
	for k := range reachedBodies(reach, s.knots, &s.knotChunks, func(e *knotEntity) *world.World { return e.w }) {
		hv.knots[k.w] = append(hv.knots[k.w], knotSliverOf(k))
		byID := hv.knotByID[k.w]
		if byID == nil {
			byID = make(map[int32]bool)
			hv.knotByID[k.w] = byID
		}
		byID[k.id] = true
	}
	sortSlivers(reach, hv.knots)
	s.unlockTick(&s.knotsMu)
	hv.projectiles = s.snapshotProjectileTargetsLocked(reach)
}

func (s *Server) snapshotProjectileTargetsLocked(reach *thrownReach) map[*world.World][]entity.ArrowTarget {
	out := make(map[*world.World][]entity.ArrowTarget)
	for it := range reachedBodies(reach, s.thrown, &s.thrownChunks, func(e *thrownEntity) *world.World { return e.w }) {
		t := it.throwable
		if t.Dead {
			continue
		}
		if t.Kind != entity.ThrownShulkerBullet && !t.Redirectable() {
			continue
		}
		minX, minY, minZ, maxX, maxY, maxZ := t.BlastBox()
		out[it.w] = append(out[it.w], entity.ArrowTarget{
			EntityID: t.ID, Type: t.Kind.EntityType(),
			MinX: minX, MinY: minY, MinZ: minZ, MaxX: maxX, MaxY: maxY, MaxZ: maxZ,
		})
	}
	for _, ts := range out {
		sortReached(reach, ts)
	}
	return out
}

type arrowBodies struct {
	mobs    map[int32]*entity.Mob
	clients map[int32]*client
}

func (b *arrowBodies) hurtSource(id int32) entity.HurtSource {
	return projectileHurtSource(id, b.clients[id], b.mobs[id])
}

func projectileHurtSource(id int32, c *client, m *entity.Mob) entity.HurtSource {
	if c != nil {
		return entity.HurtSource{ID: id, UUID: c.player.UUID, Living: true, Player: true, Creative: creativeClient(c)}
	}
	if m != nil && m.ID == id {
		return entity.HurtSource{ID: id, UUID: m.UUID, Living: true}
	}
	return entity.HurtSource{ID: id}
}

// The caller holds the arrow and mob locks.
func (s *Server) stepArrow(fx *arrowEffects, in *arrowTickInputs, hv *arrowHangingView, scratch *arrowTargetScratch, it *arrowEntity) {
	dim := s.dimensionOfWorld(it.w)
	targets, owner, bodies := s.arrowTargets(it, dim, in, hv, scratch)

	byPlayer := shooterIsPlayer(it.arrow.OwnerID, bodies.clients)
	it.arrow.SparePlayers = !it.w.BoolRule(world.RulePvp) && byPlayer
	it.arrow.SpareIDs = nil
	if byPlayer && !it.arrow.SparePlayers {
		it.arrow.SpareIDs = in.spareByOwner[it.arrow.OwnerID]
	}

	if it.arrow.Trident && it.arrow.Loyalty > 0 && it.arrow.DealtDamage() {
		if ownerClient := bodies.clients[it.arrow.OwnerID]; ownerClient != nil &&
			(ownerClient.player.Vitals().Dead || ownerClient.player.GameMode() == protocol.GameModeSpectator) {
			if it.arrow.Pickup == entity.PickupAllowed {
				fx.orphanDrops = append(fx.orphanDrops, it)
			}
			it.arrow.Dead = true
		}
	}

	it.queue(&fx.shots, it.w, it.arrow.X, it.arrow.Y, it.arrow.Z, it.ownerUUID)
	wasInGround := it.arrow.InGround
	it.piercingHit = it.arrow.PierceLevel > 0
	var before entity.Arrow
	var rollMark uint64
	asking := s.hitListening()
	if asking {
		before = *it.arrow
		rollMark = it.arrow.RandSrc.Mark()
	}
	it.arrow.BindLoot = nil
	if len(it.arrow.Weapon.Enchantments) > 0 {
		it.arrow.BindLoot = s.arrowLootBinder(it, bodies)
	}
	if it.riding() {
		it.arrow.VX, it.arrow.VY, it.arrow.VZ = 0, 0, 0
	}
	events := it.arrow.Step(it.w, owner, targets)
	it.arrow.BindLoot = nil
	if asking {
		if ask, held := s.arrowHitAskOf(it, &bodies, before.HitAllowed, events); held {
			it.arrow.SetPos(before.X, before.Y, before.Z)
			before.Filing = it.arrow.Filing
			*it.arrow = before
			it.arrow.RandSrc.Rewind(rollMark)
			fx.hitAsks = append(fx.hitAsks, ask)
			return
		}
		it.arrow.HitAllowed = 0
	}
	if wasInGround != it.arrow.InGround {
		it.needsSync = true
	}
	for _, ev := range events {
		s.arrowEvent(fx, in, hv, &bodies, it, dim, ev)
		if ev.Kind == entity.ArrowHitTarget || ev.Kind == entity.ArrowStuck || ev.Kind == entity.ArrowDeflected {
			it.needsSync = true
		}
	}
	fx.watchArrow(it, in.watchers[it.w], in.nearby[it.w], events)
}

func (in *arrowTickInputs) targetsIn(w *world.World, hv *arrowHangingView) *arrowWorldTargets {
	wt := in.worldTargets[w]
	if wt == nil {
		wt = &arrowWorldTargets{
			hasNonLivingTargets: len(hv.frames[w])+len(hv.paintings.byWorld[w])+len(hv.knots[w])+len(hv.projectiles[w])+
				len(in.boatsByWorld[w])+len(in.standsByWorld[w])+len(in.crystalsByWorld[w])+len(in.cushionsByWorld[w])+len(in.blocklikeByWorld[w]) != 0,
		}
		watchers, mannequins := in.watchers[w], in.mannequins.byWorld[w]
		if count := len(watchers) + len(mannequins); count != 0 {
			wt.targets = make([]entity.ArrowTarget, 0, count)
			wt.index = make(map[int32]int, count)
		}
		if len(watchers) != 0 {
			wt.clients = make(map[int32]*client, len(watchers))
		}
		for _, watcher := range watchers {
			target := watcher.c.projectileTarget(watcher.pos, projectileUnhittable(watcher.c))
			target.RootVehicle = in.boatRoots[target.EntityID]
			wt.targets = append(wt.targets, target)
			wt.clients[target.EntityID] = watcher.c
		}
		wt.targets = append(wt.targets, mannequins...)
		byID := func(a, b entity.ArrowTarget) int { return cmp.Compare(a.EntityID, b.EntityID) }
		slices.SortFunc(wt.targets[:len(watchers)], byID)
		slices.SortFunc(wt.targets[len(watchers):], byID)
		for i, target := range wt.targets {
			wt.index[target.EntityID] = i
		}
		if in.worldTargets == nil {
			in.worldTargets = make(map[*world.World]*arrowWorldTargets)
		}
		in.worldTargets[w] = wt
	}
	return wt
}

// The arrow and mob locks are held until the scratch is done being read.
func (s *Server) arrowTargets(it *arrowEntity, dim *dimension, in *arrowTickInputs, hv *arrowHangingView, scratch *arrowTargetScratch) (targets []entity.ArrowTarget, owner *entity.ArrowTarget, bodies arrowBodies) {
	ownerID := it.arrow.OwnerID
	if ownerID == 0 && it.arrow.InGround {
		return nil, nil, bodies
	}
	wt := in.targetsIn(it.w, hv)
	bodies.clients = wt.clients
	targets = wt.targets
	if ownerID != 0 {
		if i, ok := wt.index[ownerID]; ok {
			owner = &targets[i]
		}
	}
	hasMobs := len(dim.mobs.book) != 0
	if !hasMobs && (it.arrow.InGround || !wt.hasNonLivingTargets) {
		return targets, owner, bodies
	}

	scratch.targets = scratch.targets[:0]
	clear(scratch.byID)
	// Capped so a sliver appended below cannot write into the shared list.
	targets = targets[:len(targets):len(targets)]
	var mobOwner *entity.Mob
	if hasMobs && ownerID != 0 && owner == nil {
		if ent := s.mobByEntityIDLocked(it.w, ownerID); ent != nil {
			mobOwner = ent.mob
		}
	}
	if it.arrow.InGround {
		if mobOwner != nil {
			owner = scratch.addMob(mobOwner, ownerID, in.boatRoots[mobOwner.ID])
		}
		bodies.mobs = scratch.byID
		return targets, owner, bodies
	}
	boxMinX, boxMinY, boxMinZ, boxMaxX, boxMaxY, boxMaxZ := it.arrow.SweptBox()
	if hasMobs {
		box := [6]float64{boxMinX, boxMinY - 1, boxMinZ, boxMaxX, boxMaxY + 1, boxMaxZ}
		for _, m := range wt.mobsInSweep(dim.mobs, box, mobOwner, scratch) {
			shooter := scratch.addMob(m, ownerID, in.boatRoots[m.ID])
			if shooter != nil {
				owner = shooter
			}
		}
		if len(scratch.targets) != 0 {
			targets = append(scratch.targets, targets...)
		}
	}
	bodies.mobs = scratch.byID
	for _, f := range hv.frames[it.w] {
		if !rules.BoxesIntersect(
			[3]float64{boxMinX, boxMinY, boxMinZ}, [3]float64{boxMaxX, boxMaxY, boxMaxZ},
			[3]float64{f.minX, f.minY, f.minZ}, [3]float64{f.maxX, f.maxY, f.maxZ}) {
			continue
		}
		targets = append(targets, entity.ArrowTarget{
			EntityID: f.id,
			Type:     f.typ,
			MinX:     f.minX, MinY: f.minY, MinZ: f.minZ,
			MaxX: f.maxX, MaxY: f.maxY, MaxZ: f.maxZ,
		})
	}
	for _, p := range hv.paintings.byWorld[it.w] {
		if !rules.BoxesIntersect(
			[3]float64{boxMinX, boxMinY, boxMinZ}, [3]float64{boxMaxX, boxMaxY, boxMaxZ},
			[3]float64{p.minX, p.minY, p.minZ}, [3]float64{p.maxX, p.maxY, p.maxZ}) {
			continue
		}
		targets = append(targets, entity.ArrowTarget{
			EntityID: p.id,
			Type:     protocol.EntityTypePainting,
			MinX:     p.minX, MinY: p.minY, MinZ: p.minZ,
			MaxX: p.maxX, MaxY: p.maxY, MaxZ: p.maxZ,
		})
	}
	for _, k := range hv.knots[it.w] {
		if !rules.BoxesIntersect(
			[3]float64{boxMinX, boxMinY, boxMinZ}, [3]float64{boxMaxX, boxMaxY, boxMaxZ},
			[3]float64{k.minX, k.minY, k.minZ}, [3]float64{k.maxX, k.maxY, k.maxZ}) {
			continue
		}
		targets = append(targets, entity.ArrowTarget{
			EntityID: k.id,
			Type:     protocol.EntityTypeLeashKnot,
			MinX:     k.minX, MinY: k.minY, MinZ: k.minZ,
			MaxX: k.maxX, MaxY: k.maxY, MaxZ: k.maxZ,
		})
	}
	for _, bt := range in.boatsByWorld[it.w] {
		if !rules.BoxesIntersect(
			[3]float64{boxMinX, boxMinY, boxMinZ}, [3]float64{boxMaxX, boxMaxY, boxMaxZ},
			[3]float64{bt.MinX, bt.MinY, bt.MinZ}, [3]float64{bt.MaxX, bt.MaxY, bt.MaxZ}) {
			continue
		}
		targets = append(targets, bt)
	}
	for _, st := range in.standsByWorld[it.w] {
		if !rules.BoxesIntersect(
			[3]float64{boxMinX, boxMinY, boxMinZ}, [3]float64{boxMaxX, boxMaxY, boxMaxZ},
			[3]float64{st.MinX, st.MinY, st.MinZ}, [3]float64{st.MaxX, st.MaxY, st.MaxZ}) {
			continue
		}
		targets = append(targets, st)
	}
	for _, cr := range in.crystalsByWorld[it.w] {
		if !rules.BoxesIntersect(
			[3]float64{boxMinX, boxMinY, boxMinZ}, [3]float64{boxMaxX, boxMaxY, boxMaxZ},
			[3]float64{cr.MinX, cr.MinY, cr.MinZ}, [3]float64{cr.MaxX, cr.MaxY, cr.MaxZ}) {
			continue
		}
		targets = append(targets, cr)
	}
	for _, cu := range in.cushionsByWorld[it.w] {
		if rules.BoxesIntersect(
			[3]float64{boxMinX, boxMinY, boxMinZ}, [3]float64{boxMaxX, boxMaxY, boxMaxZ},
			[3]float64{cu.MinX, cu.MinY, cu.MinZ}, [3]float64{cu.MaxX, cu.MaxY, cu.MaxZ}) {
			targets = append(targets, cu)
		}
	}
	for _, bl := range in.blocklikeByWorld[it.w] {
		if rules.BoxesIntersect(
			[3]float64{boxMinX, boxMinY, boxMinZ}, [3]float64{boxMaxX, boxMaxY, boxMaxZ},
			[3]float64{bl.MinX, bl.MinY, bl.MinZ}, [3]float64{bl.MaxX, bl.MaxY, bl.MaxZ}) {
			targets = append(targets, bl)
		}
	}
	for _, b := range hv.projectiles[it.w] {
		if rules.BoxesIntersect(
			[3]float64{boxMinX, boxMinY, boxMinZ}, [3]float64{boxMaxX, boxMaxY, boxMaxZ},
			[3]float64{b.MinX, b.MinY, b.MinZ}, [3]float64{b.MaxX, b.MaxY, b.MaxZ}) {
			targets = append(targets, b)
		}
	}
	if len(targets) > len(wt.targets) {
		scratch.targets = targets
	}
	return targets, owner, bodies
}

// The live chunk index is guarded by mobsMu.
func (wt *arrowWorldTargets) mobsInSweep(h *mobHerd, box [6]float64, owner *entity.Mob, scratch *arrowTargetScratch) []*entity.Mob {
	mobs := scratch.mobs[:0]
	if owner != nil {
		mobs = append(mobs, owner)
	}
	if wt.mobHeights == nil {
		wt.mobHeights = make(map[world.ChunkPos][2]float64)
	}
	if area, ok := smallChunkArea(&box); ok {
		for pos := range area.each {
			mobs = wt.mobsInSweepChunk(mobs, h, pos, box, owner)
		}
	} else {
		area, bounded := chunkAreaOf(&box)
		for pos := range h.chunks.Occupied() {
			if !bounded || area.contains(pos) {
				mobs = wt.mobsInSweepChunk(mobs, h, pos, box, owner)
			}
		}
	}
	for _, m := range h.dragonBodies {
		if m == owner {
			continue
		}
		for part := range 8 {
			b := m.DragonPartBox(part)
			if rules.BoxesIntersect(
				[3]float64{box[0], box[1], box[2]}, [3]float64{box[3], box[4], box[5]},
				[3]float64{b.MinX, b.MinY, b.MinZ}, [3]float64{b.MaxX, b.MaxY, b.MaxZ}) {
				mobs = append(mobs, m)
				break
			}
		}
	}
	slices.SortFunc(mobs, func(a, b *entity.Mob) int { return cmp.Compare(a.ID, b.ID) })
	scratch.mobs = mobs
	return mobs
}

func (wt *arrowWorldTargets) mobsInSweepChunk(dst []*entity.Mob, h *mobHerd, pos world.ChunkPos, box [6]float64, owner *entity.Mob) []*entity.Mob {
	heights, cached := wt.mobHeights[pos]
	if cached {
		if heights[1] <= box[1] || heights[0] >= box[4] {
			return dst
		}
	} else {
		heights = [2]float64{math.Inf(1), math.Inf(-1)}
	}
	h.chunks.Visit(pos, func(m *entity.Mob) bool {
		if m.Type == entity.TypeEnderDragon {
			return true
		}
		x0, y0, z0, x1, y1, z1 := m.BlastBox()
		if !cached {
			heights[0] = min(heights[0], y0)
			heights[1] = max(heights[1], y1)
		}
		if m != owner && rules.BoxesIntersect(
			[3]float64{box[0], box[1], box[2]}, [3]float64{box[3], box[4], box[5]},
			[3]float64{x0, y0, z0}, [3]float64{x1, y1, z1}) {
			dst = append(dst, m)
		}
		return true
	})
	if !cached {
		wt.mobHeights[pos] = heights
	}
	return dst
}

func (scratch *arrowTargetScratch) addMob(m *entity.Mob, ownerID, root int32) *entity.ArrowTarget {
	start := len(scratch.targets)
	scratch.targets = entity.MobProjectileTargets(scratch.targets, m, mobEntityType(m.Type), root)
	if scratch.byID == nil {
		scratch.byID = make(map[int32]*entity.Mob)
	}
	var owner *entity.ArrowTarget
	for i := start; i < len(scratch.targets); i++ {
		target := &scratch.targets[i]
		scratch.byID[target.EntityID] = m
		if target.EntityID == ownerID {
			owner = target
		}
	}
	return owner
}

func (fx *arrowEffects) watchArrow(it *arrowEntity, watchers []arrowWatcher, near *nearbyPlayers, events []entity.ArrowEvent) {
	body := arrowTracker.body(it)
	mt := body.schedule(it.takeSync())

	var motion *outbound
	if mt.gate && it.motionDue(it.arrow.VX, it.arrow.VY, it.arrow.VZ, true) {
		motion = &outbound{id: protocol.IDPlaySetEntityMotion,
			data: entityVelocityPayload(it.arrow.ID, it.arrow.VX, it.arrow.VY, it.arrow.VZ)}
	}

	now := arrowMetadataStateOf(it)
	for _, i := range body.watchers(near) {
		w := watchers[i]
		if w.c.theWorld() != it.w {
			continue // crossed to another dimension since the snapshot
		}
		was, seen := body.settle(w.c, w.pos.X, w.pos.Z, w.chunkRadius, &fx.track)
		if !seen {
			continue
		}
		if motion != nil {
			fx.track.moves.add(w.c, *motion)
		}
		if was.own != now {
			if slices.ContainsFunc(events, func(e entity.ArrowEvent) bool { return e.Kind == entity.ArrowEffectFaded }) {
				fx.metas.add(w.c, outbound{id: protocol.IDPlayEntityEvent, data: entityEventPayload(it.arrow.ID, protocol.EntityStatusArrowEffectPuff)})
			}
			if data := arrowMetadataDeltaPayload(it, was.own); data != nil {
				fx.metas.add(w.c, outbound{id: protocol.IDPlayEntityMetadata, data: data})
			}
			was.own = now
		}
		if mt.gate {
			body.moveTold(was, w.c, mt, &fx.track)
		}

		takeable := it.arrow.CanPickUp(w.creative)
		if it.arrow.Trident {
			takeable = tridentCanTake(it.arrow, w.c.player.EntityID, w.creative)
		}
		if takeable && arrowWithinTouch(w.pos, w.dims, it.arrow) {
			fx.pickups = append(fx.pickups, arrowPickup{arrow: it, collector: w.c})
		}
	}
}

func (s *Server) arrowEvent(fx *arrowEffects, in *arrowTickInputs, hv *arrowHangingView, bodies *arrowBodies, it *arrowEntity, dim *dimension, ev entity.ArrowEvent) {
	switch ev.Kind {
	case entity.ArrowStuck:
		if s.hitListening() {
			fx.blockHits = append(fx.blockHits, arrowBlockHit{id: it.uuid, w: it.w, hit: ev.BlockHit, x: ev.X, y: ev.Y, z: ev.Z})
		}
		fx.landings = append(fx.landings, blockProjectileLanding(it.w, ev.BlockHit, it.ownerUUID))
		if it.arrow.Channeling > 0 || !it.arrow.Weapon.Empty() {
			fx.channelHits = append(fx.channelHits, channelBlockHit(it, ev.BlockHit))
		}
		fx.sounds = append(fx.sounds, arrowHitSound(it.w, it.arrow, ev.HitSound))
		if isTargetBlock(ev.BlockHit.State) {
			fx.targetHits = append(fx.targetHits, targetBlockHit{w: it.w, block: ev.BlockHit, arrow: true, ownerID: it.arrow.OwnerID})
		}
		if isProjectileHitBlock(ev.BlockHit.State) {
			ownerID := it.arrow.OwnerID
			ownerName := ""
			ownerMode := int32(protocol.GameModeSurvival)
			if c := bodies.clients[ownerID]; c != nil {
				ownerName = c.player.Name
				ownerMode = c.player.GameMode()
			}
			pickupStack := it.arrow.PickupStack
			if it.arrow.Trident {
				pickupStack = it.arrow.Weapon // the thrown stack is also its pickup
			}
			fx.projectileHits = append(fx.projectileHits, projectileBlockHit{
				w: it.w, block: ev.BlockHit, fire: it.arrow.FireTicks > 0,
				entityType: it.entityType,
				ownerMob:   bodies.mobs[ownerID] != nil, ownerID: ownerID,
				ownerName: ownerName, ownerUUID: it.ownerUUID,
				ownerMode: ownerMode, pickupStack: pickupStack,
			})
		}
	case entity.ArrowDousedCauldron:
		if bodies.mobs[it.arrow.OwnerID] == nil || it.w.BoolRule(world.RuleMobGriefing) {
			fx.cauldronDouses = append(fx.cauldronDouses, arrowCauldron{it.w, int32(ev.X), int32(ev.Y), int32(ev.Z)})
		}
	case entity.ArrowMeltedSnow:
		fx.snowMelts = append(fx.snowMelts, projectileBlockHit{
			w: it.w, block: entity.BlockHit{X: int32(ev.X), Y: int32(ev.Y), Z: int32(ev.Z)},
			ownerMob: bodies.mobs[it.arrow.OwnerID] != nil, ownerID: it.arrow.OwnerID, ownerUUID: it.ownerUUID,
		})
	case entity.ArrowSnowflake:
		fx.flakes = append(fx.flakes, snowflakeSpot{it.w, ev.X, ev.Y, ev.Z})
	case entity.ArrowBubbleSurface:
		fx.bubbles = append(fx.bubbles, bubbleSurface{it.w, int32(ev.X), int32(ev.Y), int32(ev.Z)})
	case entity.ArrowSplashed:
		fx.splashes = append(fx.splashes, projectileSplash{w: it.w, x: ev.X, y: ev.Y, z: ev.Z,
			volume: ev.Volume, pitch: ev.Pitch, owner: it.ownerUUID})
	case entity.ArrowTridentReturn:
		fx.sounds = append(fx.sounds, pendingSound{w: it.w, sound: registry.SoundItemTridentReturn.Holder(),
			category: protocol.SoundCategoryNeutral, x: ev.X, y: ev.Y, z: ev.Z,
			volume: entity.TridentReturnVolume, pitch: 1.0})
	case entity.ArrowHitTarget:
		s.arrowHitTarget(fx, in, hv, bodies, it, dim, ev)
		fx.landings = append(fx.landings, projectileLanding{w: it.w, x: ev.X, y: ev.Y, z: ev.Z, ownerUUID: it.ownerUUID})
	case entity.ArrowDeflected:
		if d, ok := deflectedBy(it.w, bodies.mobs[ev.Target.EntityID]); ok {
			fx.deflects = append(fx.deflects, d)
		}
	}
}

// Leave the shaft registered until the deferred target's hurt resolves.
func (s *Server) arrowHitTarget(fx *arrowEffects, in *arrowTickInputs, hv *arrowHangingView, bodies *arrowBodies, it *arrowEntity, dim *dimension, ev entity.ArrowEvent) {
	if it.arrow.Channeling > 0 && ev.Target.Type != protocol.EntityTypeEnderman {
		target := ev.Target
		hit := tridentChannelHit{arrow: it, x: (target.MinX + target.MaxX) / 2, y: target.MinY, z: (target.MinZ + target.MaxZ) / 2, victim: target.Type, category: protocol.SoundCategoryNeutral}
		if m := bodies.mobs[target.EntityID]; m != nil {
			hit.x, hit.y, hit.z = m.X, m.Y, m.Z
			hit.silent = m.Silent
			hit.category = mobSoundCategory(m.Type)
		}
		if c := bodies.clients[target.EntityID]; c != nil {
			pos := c.player.Position()
			hit.x, hit.y, hit.z = pos.X, pos.Y, pos.Z
			hit.category = protocol.SoundCategoryPlayer
		}
		fx.channelHits = append(fx.channelHits, hit)
	}
	if registry.EntityType(ev.Target.Type).InTag(registry.EntityTypeTagIDRedirectableProjectile) {
		fx.redirects = append(fx.redirects, s.redirectByHitLocked(it.w, ev.Target.EntityID, bodies, it.arrow.OwnerID, it.ownerUUID))
	}
	switch target := ev.Target; {
	case target.Type == protocol.EntityTypeMannequin:
		fx.ownerHurts = markOwnerHurt(fx.ownerHurts, bodies.clients, it.arrow.OwnerID, target.EntityID)
		fx.mannequinHits = append(fx.mannequinHits, arrowMannequinHit{ent: in.mannequins.byID[target.EntityID], arrow: it, event: ev, creative: shooterCreative(it.arrow.OwnerID, bodies.clients)})
	case bodies.mobs[target.EntityID] != nil:
		m := bodies.mobs[target.EntityID]
		before := entity.ChunkAt(m.X, m.Z)
		fx.ownerHurts = markOwnerHurt(fx.ownerHurts, bodies.clients, it.arrow.OwnerID, m.ID)
		priorFire := m.FireTicks
		if ev.IgniteTicks > 0 && m.Type != entity.TypeEnderman {
			m.IgniteForTicksBy(int(ev.IgniteTicks), entity.CombustSource{By: pluginEntity{id: it.uuid}})
		}
		shooter := bodies.hurtSource(it.arrow.OwnerID)
		hit := s.arrowHurtMob(it, dim, m, ev, shooter, shooterHitSource(it.arrow.OwnerID, bodies, m))
		heights := in.worldTargets[it.w].mobHeights
		delete(heights, before)
		delete(heights, entity.ChunkAt(m.X, m.Z))
		if (hit.victimID == 0 || hit.refused) && !it.arrow.Trident {
			m.SetMetadataFireTicks(priorFire)
		}
		fx.mobHits = append(fx.mobHits, hit)
		if hit.victimID != 0 && !hit.refused {
			fx.landChanneling(it)
		}
		if it.arrow.Trident && !hit.dodged {
			fx.tridentBounces = append(fx.tridentBounces, it)
		}
	case bodies.clients[target.EntityID] != nil:
		fx.ownerHurts = markOwnerHurt(fx.ownerHurts, bodies.clients, it.arrow.OwnerID, target.EntityID)
		fx.playerHits = append(fx.playerHits, arrowPlayerHit{
			hitSound:    ev.HitSound,
			arrow:       it,
			w:           it.w,
			victim:      bodies.clients[target.EntityID],
			damage:      ev.Damage,
			igniteTicks: ev.IgniteTicks,
			effects:     arrowPostEffects(it),
			custom:      it.custom,
			x:           ev.X, y: ev.Y, z: ev.Z,
			vx: ev.VX, vy: ev.VY, vz: ev.VZ,
		})
	case hv.frameByID[it.w][target.EntityID] != nil:
		f := hv.frameByID[it.w][target.EntityID]
		shooter := bodies.clients[it.arrow.OwnerID]
		hit := arrowFrameHit{
			hitSound: ev.HitSound,
			w:        it.w,
			frameID:  f.id,
			dropless: creativeClient(shooter),
			mob:      bodies.mobs[it.arrow.OwnerID] != nil,
			arrow:    it,
		}
		if f.fixed && !hit.dropless {
			if it.arrow.Trident {
				fx.tridentBounces = append(fx.tridentBounces, it)
			} else {
				it.arrow.Bounce(it.w)
			}
			break
		}
		fx.frameHits = append(fx.frameHits, hit)
	case hv.knotByID[it.w][target.EntityID]:
		fx.knotHits = append(fx.knotHits, arrowKnotHit{
			hitSound: ev.HitSound,
			w:        it.w,
			knotID:   target.EntityID,
			arrow:    it,
			mob:      bodies.mobs[it.arrow.OwnerID] != nil,
			creative: creativeClient(bodies.clients[it.arrow.OwnerID]),
		})
	case hv.paintings.byIDWorld[it.w][target.EntityID]:
		shooter := bodies.clients[it.arrow.OwnerID]
		fx.paintingHits = append(fx.paintingHits, paintingHit{
			hitSound:   ev.HitSound,
			w:          it.w,
			paintingID: target.EntityID,
			dropless:   creativeClient(shooter),
			mob:        bodies.mobs[it.arrow.OwnerID] != nil,
			arrow:      it,
		})
	case in.boatsByID[target.EntityID]:
		shooter := bodies.clients[it.arrow.OwnerID]
		fx.boatHits = append(fx.boatHits, boatProjectileBlow{
			hitSound: ev.HitSound,
			w:        it.w,
			boatID:   target.EntityID,
			damage:   ev.Damage,
			dropless: creativeClient(shooter),
			arrow:    it,
			ownerID:  it.arrow.OwnerID,
			fire:     it.arrow.FireTicks > 0,
			speedSq:  it.arrow.VX*it.arrow.VX + it.arrow.VY*it.arrow.VY + it.arrow.VZ*it.arrow.VZ,
		})
	case target.Type == protocol.EntityTypeShulkerBullet:
		if b := s.bulletByIDLocked(it.w, target.EntityID); b != nil {
			fx.bulletHits = append(fx.bulletHits, arrowBulletHit{bulletStrike: b.strikeBullet(), hitSound: ev.HitSound, arrow: it})
		}
	case target.Type == protocol.EntityTypeEndCrystal:
		fx.crystalHits = append(fx.crystalHits, arrowCrystalHit{
			hitSound: ev.HitSound,
			w:        it.w, crystalID: target.EntityID,
			ownerID: it.arrow.OwnerID, ownerUUID: it.ownerUUID,
			arrow: it,
		})
	case target.Type == protocol.EntityTypeCushion:
		fx.cushionHits = append(fx.cushionHits, cushionProjectileHit{
			hitSound: ev.HitSound,
			w:        it.w, id: target.EntityID, arrow: it,
			shooter: bodies.clients[it.arrow.OwnerID],
			mob:     bodies.mobs[it.arrow.OwnerID] != nil,
		})
	case target.Type == protocol.EntityTypeArmorStand:
		shooter := bodies.clients[it.arrow.OwnerID]
		fx.standHits = append(fx.standHits, arrowStandHit{
			hitSound: ev.HitSound,
			w:        it.w,
			standID:  target.EntityID,
			arrow:    it,
			dropless: creativeClient(shooter),
			mob:      bodies.mobs[it.arrow.OwnerID] != nil,
			noBuild:  shooter != nil && !rules.ModeMayBuild(shooter.player.GameMode()),
		})
	default:
		if it.arrow.Trident {
			fx.tridentBounces = append(fx.tridentBounces, it)
		} else {
			it.arrow.Bounce(it.w)
		}
	}
}

func (s *Server) arrowLootBinder(it *arrowEntity, bodies arrowBodies) func(*rules.EnchContext, *entity.ArrowTarget) {
	book := s.herdOf(it.w).book
	mobLoot := func(m *entity.Mob) *rules.LootEntity {
		if ent := book[m]; ent != nil {
			return s.mobLootLocked(ent)
		}
		e := mobLootEntity(m)
		return &e
	}
	return func(ctx *rules.EnchContext, target *entity.ArrowTarget) {
		typed := func(t int32) func() *rules.LootEntity {
			return func() *rules.LootEntity { return &rules.LootEntity{Type: registry.EntityType(t).Name()} }
		}
		ctx.BodyOf = typed(ctx.Victim)
		if m := bodies.mobs[target.EntityID]; m != nil {
			ctx.BodyOf = func() *rules.LootEntity { return mobLoot(m) }
		} else if c := bodies.clients[target.EntityID]; c != nil {
			ctx.BodyOf = victimLoot(c)
		}
		if c := bodies.clients[it.arrow.OwnerID]; c != nil {
			ctx.AttackerOf = victimLoot(c)
		} else if m := bodies.mobs[it.arrow.OwnerID]; m != nil {
			ctx.AttackerOf = func() *rules.LootEntity { return mobLoot(m) }
		}
		ctx.DirectAttackerOf = func() *rules.LootEntity {
			snap := s.snapshotOf(&arrowEntityOps, it, nil)
			if snap == nil {
				return typed(ctx.DirectAttacker)()
			}
			snap.mu = new(sync.Mutex)
			return snapshotLoot(snap)()
		}
		ctx.LootWorld = func(loot *rules.LootContext) {
			s.fillBlowWorld(it.w, loot, [3]float64{it.arrow.X, it.arrow.Y, it.arrow.Z})
		}
	}
}
