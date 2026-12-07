package server

import (
	"maps"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/raid"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// Read inputs before mobsMu, gather effects under it, and apply them after release.
func (s *Server) tickMobs() {
	// Track before physics on a frozen step so the new pose reaches the next scheduled gate.
	trackedBeforeStep := s.tickRate.Frozen()
	if trackedBeforeStep {
		s.tickMobTracking(s.trackingWatchers())
	}
	s.tickRaiderBanners()
	s.tickMobLoot()
	in := s.resetMobTickInputs()
	villageTick := s.raidTick()
	for _, dim := range s.allDims() {
		if dim.villageView == nil {
			dim.villageView = &villageView{dim: dim}
		}
		dim.villageView.tick = villageTick
	}
	s.restoreMobLeashes()
	known := s.readMobTickInputs(in)
	fx := newMobEffects(s)
	fx.sends, s.mobTickSends = s.mobTickSends[:0], nil
	fx.departures = s.sweepDepartingEntities()
	s.stepOffDepartingVehicles(fx.departures)
	// Read hulls before taking mobsMu. A mob move cannot nest boatsMu under it.
	s.readMobReach()
	hulls := s.nearHullsByWorld()
	s.readMobVehicleCrowds(in)
	foxItems := s.foxItemView()
	raidCenters := s.lootRaidCenters()
	s.readHerdInputs(in)
	in.stands = s.armorStandRamTargets()

	s.lockTick(&s.mobsMu)
	for _, r := range in.treasures {
		r.m.SetDolphinTreasure(r.x, r.z, r.found)
	}
	s.addMobHolders(in)
	if len(in.hurtOwners) != 0 {
		for _, dim := range s.allDims() {
			for _, corpse := range dim.mobs.dying {
				if _, remembered := in.hurtOwners[corpse.ent.uuid]; remembered {
					in.hurtEntities[corpse.ent.uuid] = hurtEntityState{corpse.id, true}
				}
			}
		}
	}
	for _, dim := range s.allDims() {
		t := mobDimTick{s: s, dim: dim, h: dim.mobs, w: dim.w, known: known, prepared: in.prepared[dim.w], hulls: hulls, foxItems: foxItems, raidCenters: raidCenters[dim.w]}
		// navChangesMu is a leaf lock, so it may be taken under mobsMu.
		dim.navChangesMu.Lock()
		t.navChanges, dim.navChanges = dim.navChanges, dim.navSpare[:0]
		dim.navChangesMu.Unlock()
		t.step(&fx, in, trackedBeforeStep)
		dim.navSpare = t.navChanges[:0]
	}
	fx.protection = s.takeMobProtection()
	s.unlockTick(&s.mobsMu)

	fx.apply(s, in)
	s.recycleMobTickSends(fx.sends)
}

func (s *Server) recycleMobTickSends(sends []mobSend) {
	clear(sends)
	s.mobTickSends = sends[:0]
}

type mobTickInputs struct {
	players map[*world.World][]entity.Player
	inWorld map[*world.World][]*client

	byEntityID map[int32]*entity.Player

	clientByEntityID map[int32]*client

	hurtEntities map[uuid.UUID]hurtEntityState

	hurtOwners map[uuid.UUID]int32

	holders map[*world.World][]entity.LeashHolder

	inputVersion map[*world.World]uint64

	prepared map[*world.World]bool

	teams       map[string]string
	playerTeams map[uuid.UUID]string

	teamRules map[string]entity.CollisionRule
	// Read neighbor power before mobsMu because the physics lock comes first.
	sulfurPower map[sulfurPowerCell]bool

	treasures []dolphinTreasureInput

	parrotOwners map[uuid.UUID]bool

	holderSpans []holderSpan

	heldIDs    map[int32]bool
	heldWalked bool

	stands map[*world.World][]entity.StandTarget
}

type holderSpan struct {
	holder entity.LeashHolder
	w      *world.World
}

func (s *Server) resetMobTickInputs() *mobTickInputs {
	in := &s.mobInputs
	if in.players == nil {
		in.players = make(map[*world.World][]entity.Player)
		in.inWorld = make(map[*world.World][]*client)
		in.byEntityID = make(map[int32]*entity.Player)
		in.hurtEntities = make(map[uuid.UUID]hurtEntityState)
		in.hurtOwners = make(map[uuid.UUID]int32)
		in.playerTeams = make(map[uuid.UUID]string)
		in.clientByEntityID = make(map[int32]*client)
		in.holders = make(map[*world.World][]entity.LeashHolder, len(s.allDims()))
		in.sulfurPower = make(map[sulfurPowerCell]bool)
		in.inputVersion = make(map[*world.World]uint64, len(s.allDims()))
	}
	for w, ps := range in.players {
		clear(ps)
		in.players[w] = ps[:0]
	}
	for w, cs := range in.inWorld {
		clear(cs)
		in.inWorld[w] = cs[:0]
	}
	for w, hs := range in.holders {
		clear(hs)
		in.holders[w] = hs[:0]
	}
	clear(in.byEntityID)
	clear(in.hurtEntities)
	clear(in.hurtOwners)
	clear(in.playerTeams)
	clear(in.clientByEntityID)
	clear(in.sulfurPower)
	clear(in.treasures)
	in.treasures = in.treasures[:0]
	clear(in.holderSpans)
	in.holderSpans = in.holderSpans[:0]
	in.parrotOwners, in.teams, in.teamRules, in.stands = nil, nil, nil, nil
	clear(in.inputVersion)
	return in
}

func (s *Server) readMobTickInputs(in *mobTickInputs) (known map[uuid.UUID]bool) {
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()

	in.parrotOwners = s.tamedParrotOwners()
	players := in.players
	in.teams = s.scoreboard.MemberTeams()
	in.teamRules = s.teamCollisionRules()
	byEntityID, clientByEntityID, inWorld := in.byEntityID, in.clientByEntityID, in.inWorld
	for _, c := range clients {
		w := c.theWorld()
		state := c.player.MobSnapshot()
		pos, vel, movement := state.Position, state.Velocity, state.KnownMovement
		c.stepVelocity(w, pos.OnGround)
		vitals := &state.Vitals
		mode := vitals.GameMode
		snapshot := entity.Player{Age: vitals.AgeTicks,
			X: pos.X, Y: pos.Y, Z: pos.Z,
			VX: vel.X, VY: vel.Y, VZ: vel.Z,
			KnownVX: movement.X, KnownVY: movement.Y, KnownVZ: movement.Z,
			Yaw: float64(pos.Yaw), Pitch: float64(pos.Pitch),
			UUID:          c.player.UUID,
			Team:          in.teams[c.player.Name],
			TeamCollision: in.teamRules[in.teams[c.player.Name]],
			HeldItem:      state.Equipment[0],
			OffHandItem:   state.Equipment[1],
			EntityID:      c.player.EntityID,
			Huntable: !vitals.Dead &&
				mode != protocol.GameModeCreative &&
				mode != protocol.GameModeSpectator,
			Pushable: !vitals.Dead &&
				mode != protocol.GameModeSpectator,
			Passenger: c.isPassenger(),

			Spectator: mode == protocol.GameModeSpectator,
			Creative:  mode == protocol.GameModeCreative,
			Dead:      vitals.Dead,

			Sneaking:   state.Appearance.Sneaking,
			Sprinting:  state.Appearance.Sprinting,
			Swimming:   state.Appearance.Swimming,
			Sleeping:   state.Sleep.Lying,
			SleepTimer: state.Sleep.Ticks,
			Invisible:  state.Invisible,

			Health:   vitals.Health,
			Slowed:   state.Slowed,
			Poisoned: state.Poisoned,
			Weakened: state.Weakened,
			Hero:     state.Hero,
		}
		copy(snapshot.Worn[:], state.Equipment[2:])
		dims := c.dims(state.Appearance.Pose)
		snapshot.Width, snapshot.Height, snapshot.EyeHeight = dims.Width, dims.Height, dims.EyeHeight
		if snapshot.Passenger {
			c.mobRiderSnapshot(&snapshot)
		}
		c.shoulderSnapshot(&snapshot, pos, in.parrotOwners[c.player.UUID])
		if vitals.LastHurtBy != 0 && vitals.AgeTicks-vitals.LastHurtByAge <= lastHurtByMemory {
			snapshot.HurtBy, snapshot.HurtByStamp = vitals.LastHurtBy, vitals.LastHurtByAge
		}
		snapshot.HurtNoWolfRetaliation = vitals.LastHurtNoWolfRetaliation
		snapshot.HurtMob, snapshot.HurtMobStamp = vitals.LastHurtMob, vitals.LastHurtMobAge
		if cap(players[w]) < len(clients) {
			players[w] = slices.Grow(players[w], len(clients))
			inWorld[w] = slices.Grow(inWorld[w], len(clients))
		}
		players[w] = append(players[w], snapshot)
		holder := c.leashHolderAt(pos, dims, movement, !snapshot.Dead && !snapshot.Spectator)
		in.holderSpans = append(in.holderSpans, holderSpan{w: w, holder: holder})
		in.playerTeams[c.player.UUID] = snapshot.Team
		byEntityID[c.player.EntityID] = &players[w][len(players[w])-1]
		clientByEntityID[c.player.EntityID] = c
		in.hurtEntities[c.player.UUID] = hurtEntityState{c.player.EntityID, snapshot.Dead}
		inWorld[w] = append(inWorld[w], c)
	}
	s.lockTick(&s.knotsMu)
	for _, k := range s.knots {
		in.holderSpans = append(in.holderSpans, holderSpan{holder: knotHolderSnapshot(k), w: k.w})
	}
	s.unlockTick(&s.knotsMu)
	s.addVehicleHolders(in)
	holders := in.holders
	for _, dim := range s.allDims() {
		for _, hs := range in.holderSpans {
			holder := hs.holder
			holder.SameLevel = hs.w == dim.w
			holders[dim.w] = append(holders[dim.w], holder)
		}
	}

	force := s.mobTickForce
	s.mobTickForce = false
	if in.prepared == nil {
		in.prepared = make(map[*world.World]bool, len(s.allDims()))
	}
	clear(in.prepared)
	anyPrepared := false
	s.lockTick(&s.mobsMu)
	for _, dim := range s.allDims() {
		h := dim.mobs
		if force || !h.wakeSetOK || h.wakeSet != dim.w.ChunkSetVersion() || len(h.wokenForWrite) > 0 {
			in.prepared[dim.w] = true
			anyPrepared = true
		}
	}
	s.unlockTick(&s.mobsMu)
	if !anyPrepared {
		return nil
	}
	if s.mobTickKnown == nil {
		s.mobTickKnown = make(map[uuid.UUID]bool)
	}
	known = s.mobTickKnown
	clear(known)
	s.liveEntityUUIDsInto(known)
	for _, dim := range s.allDims() {
		if in.prepared[dim.w] {
			in.inputVersion[dim.w] = dim.w.ChunkSetVersion()
		}
	}
	return known
}

func (c *client) mobRiderSnapshot(p *entity.Player) {
	s := c.srv
	boat, cart := c.vehicle.Load(), c.minecart.Load()
	if mount := c.mount.Load(); mount != nil && boat == nil && cart == nil {
		s.mobsMu.Lock()
		m := mount.mob
		p.OnHappyGhast = m.Type == entity.TypeHappyGhast
		p.NautilusDriver = entity.IsNautilus(m.Type) && mount.rider == c && !m.Horse.Saddle.Empty()
		p.RideBox = entity.NewAABB(m.BlastBox())
		root := m.RootVehicle()
		p.RideRoot.X, p.RideRoot.Y, p.RideRoot.Z, p.RideRoot.Top = root.X, root.Y, root.Z, root.Y+root.BbHeight()
		if ent := s.herdOf(mount.w).book[root]; ent != nil {
			boat, cart = ent.vehicle, ent.cart
		}
		s.mobsMu.Unlock()
		if boat == nil && cart == nil {
			return
		}
	}

	var box entity.AABB
	var x, y, z, height float64
	switch {
	case boat != nil:
		s.boatsMu.Lock()
		p.BoatDriver = boat.driver() == c
		box = entity.NewAABB(boat.boat.Box())
		x, y, z, height = boat.boat.X, boat.boat.Y, boat.boat.Z, entity.BoatHeight
		s.boatsMu.Unlock()
	case cart != nil:
		s.minecartsMu.Lock()
		box = entity.NewAABB(cart.cart.Box())
		x, y, z, height = cart.cart.X, cart.cart.Y, cart.cart.Z, entity.MinecartHeight
		s.minecartsMu.Unlock()
	default:
		cushion := c.cushion.Load()
		if cushion == nil {
			return
		}
		s.fixturesMu.Lock()
		box = entity.NewAABB(entity.FixtureBox(cushion.kind, cushion.tag, cushion.x, cushion.y, cushion.z))
		x, y, z, height = cushion.x, cushion.y, cushion.z, entity.CushionHeight
		s.fixturesMu.Unlock()
	}
	if p.RideBox == (entity.AABB{}) {
		p.RideBox = box
	}
	p.RideRoot.X, p.RideRoot.Y, p.RideRoot.Z, p.RideRoot.Top = x, y, z, y+height
}

func (s *Server) stepOffDepartingVehicles(departures []departure) {
	vehicles := 0
	for _, d := range departures {
		switch v := d.body.(type) {
		case *boatEntity:
			vehicles++
		case *minecartEntity:
			if len(v.mobs) > 0 {
				vehicles++
			}
		}
	}
	if vehicles == 0 {
		return
	}
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for i := range departures {
		d := &departures[i]
		switch v := d.body.(type) {
		case *minecartEntity:
			for _, ent := range v.mobs {
				ent.cart = nil
				ent.mob.RidesVehicle = false
			}
			d.riders = v.mobs
			v.mobs = nil
		case *boatEntity:
			for _, p := range v.passengers {
				if p.c != nil {
					p.c.vehicle.Store(nil)
					continue
				}
				p.ent.vehicle = nil
				p.ent.mob.RidesVehicle = false
				d.riders = append(d.riders, p.ent)
			}
			v.passengers = nil
			hullRidersChanged()
		}
	}
}

// Keep input and effect pointers out of this struct so it can stay on the stack.
type mobDimTick struct {
	s   *Server
	dim *dimension
	h   *mobHerd
	w   *world.World

	known map[uuid.UUID]bool

	prepared bool

	sulfurPortalCooling map[*entity.Mob]bool

	hulls    map[*world.World][]entity.AABB
	foxItems map[*entity.Mob][]entity.FoxItem

	raidCenters []raid.Pos

	corpses []dyingMob

	navChanges []entity.Waypoint
}

func (t *mobDimTick) step(fx *mobEffects, in *mobTickInputs, trackedBeforeStep bool) {
	t.leaveUnloadedChunks(fx, in)
	t.wakeLoadedChunks(fx, in)
	t.markDormant(in)
	t.crossPortals(fx)
	dyingCount := len(t.h.dying)
	events := t.advance(fx, in)
	fx.tradeDraws = append(fx.tradeDraws, t.dim.tradeDraws...)
	clear(t.dim.tradeDraws)
	t.dim.tradeDraws = t.dim.tradeDraws[:0]
	t.mountGameEvents(fx, events)
	for _, ev := range events {
		t.event(fx, in, ev)
	}
	clear(events)
	t.h.events = events[:0]
	t.noteMoves(fx)
	t.scheduleMovement(fx, in, trackedBeforeStep)
	t.countCorpses(fx, dyingCount)
}

func (t *mobDimTick) deferDepartures(fx *mobEffects) {
	w := t.w
	var last world.ChunkPos
	haveLast := false
	for _, m := range t.h.herd {
		pos := herdChunk(m)
		if haveLast && pos == last {
			continue
		}
		last, haveLast = pos, true
		if !w.ChunkLoaded(pos) {
			t.s.mobTickForce = true
			return
		}
	}
	for _, d := range fx.departures {
		if d.w == w && !w.ChunkLoaded(d.pos) {
			t.s.mobTickForce = true
			return
		}
	}
}

func (t *mobDimTick) leaveUnloadedChunks(fx *mobEffects, in *mobTickInputs) {
	s, h, w := t.s, t.h, t.w
	if !t.prepared {
		t.deferDepartures(fx)
		return
	}
	unloadedSeen := make(map[world.ChunkPos]bool)
	inputChanges, _, inputOK := w.LoadedChangesSince(in.inputVersion[w], nil)
	var firstChange map[world.ChunkPos]bool
	if len(inputChanges) > 0 {
		firstChange = make(map[world.ChunkPos]bool, len(inputChanges))
		for _, c := range inputChanges {
			if _, ok := firstChange[c.Pos]; !ok {
				firstChange[c.Pos] = c.Loaded
			}
		}
	}
	var lastPos world.ChunkPos
	var lastGone, haveLast bool
	unloaded := func(pos world.ChunkPos) bool {
		if haveLast && pos == lastPos {
			return lastGone
		}
		gone := false
		if first, changed := firstChange[pos]; inputOK && (!changed || first) {
			var ok bool
			if gone, ok = unloadedSeen[pos]; !ok {
				gone = !w.ChunkLoaded(pos)
				unloadedSeen[pos] = gone
			}
		}
		lastPos, lastGone, haveLast = pos, gone, true
		return gone
	}

	alive := h.herd[:0]
	gone := make(map[world.ChunkPos][]*entity.Mob)
	for _, m := range h.herd {
		pos := herdChunk(m)
		if !unloaded(pos) {
			alive = append(alive, m)
			continue
		}
		gone[pos] = append(gone[pos], m)
	}
	h.setHerd(alive)
	goneTags := make(map[world.ChunkPos][]nbt.Tag)
	var steppedOff map[*mobEntity]uuid.UUID
	for i, d := range fx.departures {
		if d.w != w {
			continue
		}
		if _, ok := h.woken[d.pos]; !ok || !unloaded(d.pos) {
			continue
		}
		goneTags[d.pos] = append(goneTags[d.pos], d.tag)
		fx.departures[i].boxed = true
		for _, ent := range d.riders {
			if steppedOff == nil {
				steppedOff = make(map[*mobEntity]uuid.UUID)
			}
			steppedOff[ent], _ = entityUUIDOfTag(d.tag)
		}
		if _, ok := gone[d.pos]; !ok {
			gone[d.pos] = nil
		}
	}
	forgotten := 0
	retire := func(pos world.ChunkPos) {
		if _, ok := h.woken[pos]; !ok {
			return
		}
		if _, ok := gone[pos]; ok || !unloaded(pos) {
			return
		}
		if h.listed[pos] {
			gone[pos] = nil
			return
		}
		forgotten++
		delete(h.woken, pos)
		delete(h.wokenForWrite, pos)
		delete(h.carried, pos)
		delete(h.listed, pos)
	}
	if changes, ok := h.changesSince(w); ok {
		for _, c := range changes {
			retire(c.Pos)
		}
	} else {
		for pos := range h.woken {
			retire(pos)
		}
	}
	if forgotten >= 256 && len(h.woken)*4 < forgotten {
		woken := make(map[world.ChunkPos]struct{}, len(h.woken))
		maps.Copy(woken, h.woken)
		listed := make(map[world.ChunkPos]bool, len(h.listed))
		maps.Copy(listed, h.listed)
		h.woken, h.listed = woken, listed
	}
	var live map[uuid.UUID]bool
	for pos := range gone {
		if _, ok := h.woken[pos]; ok {
			continue
		}
		if live == nil {
			live = h.liveWith(t.known)
		}
		gone[pos] = append(gone[pos], h.wakeForWrite(pos, s, live)...)
	}
	written := make(map[world.ChunkPos]struct{}, len(gone))
	fx.written[w] = written
	for pos, mobs := range gone {
		h.boxMobs(pos, mobs, goneTags[pos], steppedOff)
		delete(h.woken, pos)
		delete(h.wokenForWrite, pos)
		// Pending snapshots remain the source for reload until the write succeeds.
		delete(h.carried, pos)
		delete(h.listed, pos)
		written[pos] = struct{}{}
		for _, m := range mobs {
			h.forget(m)
			fx.remove(w, m.ID)
		}
	}

	// Release the UUID reservation so a chunk that returns within this tick can wake its bodies.
	for _, d := range fx.departures {
		if _, ok := written[d.pos]; !ok || d.w != w || !d.boxed {
			continue
		}
		if identity, ok := entityUUIDOfTag(d.tag); ok {
			delete(t.known, identity)
		}
	}
}

func (t *mobDimTick) wakeLoadedChunks(fx *mobEffects, in *mobTickInputs) {
	s, h, w := t.s, t.h, t.w
	fx.loaded.teams = append(fx.loaded.teams, h.writeTeams...)
	h.writeTeams = nil
	version := w.ChunkSetVersion()
	if h.wakeSetOK && h.wakeSet == version && len(h.wokenForWrite) == 0 {
		return
	}
	var due []world.ChunkPos
	if changes, ok := h.changesSince(w); ok {
		for _, c := range changes {
			if _, woken := h.woken[c.Pos]; !woken && w.ChunkLoaded(c.Pos) {
				due = append(due, c.Pos)
			}
		}
		for pos := range h.wokenForWrite {
			if w.ChunkLoaded(pos) {
				due = append(due, pos)
			}
		}
	} else {
		positions := w.LoadedChunkPositions()
		due = positions[:0]
		for _, pos := range positions {
			if _, ok := h.woken[pos]; !ok || h.wokenForWrite[pos] {
				due = append(due, pos)
			}
		}
	}
	if len(due) == 0 {
		h.wakeSet, h.wakeSetOK = version, true
		h.logVersion, h.logOK = in.inputVersion[w], true
		return
	}
	if !t.prepared {
		s.mobTickForce = true
		return
	}
	for _, e := range h.book {
		t.known[e.uuid] = true
	}
	for _, pos := range due {
		var woken wakeResult
		if _, ok := h.woken[pos]; !ok {
			h.woken[pos] = struct{}{}
			woken = h.wake(pos, s, t.known, false)
		} else if h.wokenForWrite[pos] {
			delete(h.wokenForWrite, pos)
			carried := h.carried[pos]
			delete(h.carried, pos)
			woken = h.standUp(pos, carried, s, t.known, false, true)
		} else {
			continue
		}
		fx.loaded.add(woken)
	}
	h.logVersion, h.logOK = in.inputVersion[w], true
}

func (h *mobHerd) changesSince(w *world.World) ([]world.LoadedChange, bool) {
	if !h.logOK {
		return nil, false
	}
	changes, _, ok := w.LoadedChangesSince(h.logVersion, h.changes[:0])
	h.changes = changes
	return changes, ok
}

func (t *mobDimTick) crossPortals(fx *mobEffects) {
	h, w := t.h, t.w
	if h.portalAtRest && !w.HasPortalBlocks() {
		return
	}
	portalHerd := h.herd[:0]
	var crossing map[*entity.Mob]bool
	atRest := true
	for _, m := range h.herd {
		ent := h.record(m)
		if ent != nil && (ent.portal.Cooldown > 0 || ent.portal.Inside > 0) {
			atRest = false
		}
		if ent == nil || m.Dormant || m.Type == entity.TypeEnderDragon || !m.CanUsePortal() {
			portalHerd = append(portalHerd, m)
			continue
		}
		if m.Type == entity.TypeSulfurCube && ent.portal.Cooldown > 0 {
			if t.sulfurPortalCooling == nil {
				t.sulfurPortalCooling = make(map[*entity.Mob]bool)
			}
			t.sulfurPortalCooling[m] = true
		}
		var state uint16
		if m.Vehicle == nil && !m.RidesVehicle && !m.Discarded {
			state = w.BlockAt(rules.BlockOf(m.X), rules.BlockOf(m.Y), rules.BlockOf(m.Z))
			t.s.notePortalTouch(nil, ent.uuid, w, m.X, m.Y, m.Z, state)
		}
		kind, due := ent.portal.Step(state, rules.PortalTransitionTime, portalCooldownTicks)
		if ent.portal.Cooldown > 0 || ent.portal.Inside > 0 || state == rules.EndGatewayState {
			atRest = false
		}
		if !due {
			if state == rules.EndGatewayState && !m.Dead {
				srv := t.s
				gatewayTouchAt(&fx.gateways, w, m.X, m.Y, m.Z, gatewayTouch{
					mu: &srv.mobsMu, portal: &ent.portal, cooldown: portalCooldownTicks,
					move: func(to player.Position) { srv.gatewayMoveMob(ent, to) },
				})
			}
			portalHerd = append(portalHerd, m)
			continue
		}
		h.forget(m)
		fx.travels = append(fx.travels, mobPortalTravel{ent: ent, kind: kind, riders: h.takeRiders(m, &crossing)})
	}
	if len(crossing) > 0 {
		portalHerd = slices.DeleteFunc(portalHerd, func(m *entity.Mob) bool { return crossing[m] })
	}
	h.setHerd(portalHerd)
	h.portalAtRest = atRest && len(fx.travels) == 0
}

func (h *mobHerd) takeRiders(m *entity.Mob, crossing *map[*entity.Mob]bool) []mobPortalTravel {
	var riders []mobPortalTravel
	for _, p := range m.Passengers {
		ent := h.record(p)
		if ent == nil {
			continue
		}
		if *crossing == nil {
			*crossing = make(map[*entity.Mob]bool)
		}
		(*crossing)[p] = true
		h.forget(p)
		riders = append(riders, mobPortalTravel{ent: ent, riders: h.takeRiders(p, crossing)})
	}
	return riders
}

func (t *mobDimTick) markDormant(in *mobTickInputs) {
	var centres []world.ChunkPos
	for _, c := range in.inWorld[t.w] {
		if c.simulates() {
			centres = append(centres, playerChunk(c.player.Position()))
		}
	}
	markDormant(t.dim.gateWorld(centres), t.h.herd, t.s.simulationDistance.Load())
}

func markDormant(gw gateWorld, herd entity.Mobs, reach int32) {
	for _, m := range herd {
		m.Dormant = !gw.ticks(reach, herdChunk(m))
	}
}

type hurtEntityState struct {
	id   int32
	dead bool
}

func (t *mobDimTick) resolveHurtEntity(in *mobTickInputs, id uuid.UUID) (int32, bool) {
	if ent, _ := t.s.mobByUUIDLocked(id, t.dim); ent != nil {
		return ent.mob.ID, !ent.mob.Alive()
	}
	if state, ok := in.hurtEntities[id]; ok {
		return state.id, state.dead
	}
	return in.hurtOwners[id], false
}

func (t *mobDimTick) advance(fx *mobEffects, in *mobTickInputs) (events []entity.MobEvent) {
	s, h, w := t.s, t.h, t.w
	for _, m := range h.herd {
		switch m.Type {
		case entity.TypeSquid, entity.TypeGlowSquid:
			m.ResolveSquidAttacker(func(id uuid.UUID) (int32, bool) { return t.resolveHurtEntity(in, id) })
		case entity.TypeSulfurCube:
			if m.SulfurCanExplode() {
				m.SetSulfurPowered(in.sulfurPower[sulfurCell(w, m)])
			}
		case entity.TypeIllusioner:
			m.Effective = s.effectiveDifficultyAt(w, m.X, m.Z)
		case entity.TypeDolphin:
			m.DolphinItems = t.foxItems[m]
		case entity.TypeNautilus, entity.TypeZombieNautilus:
			m.NautilusIdentities = h
		case entity.TypeWarden:
			m.WardenIdentities = h
		case entity.TypeAllay, entity.TypeIronGolem, entity.TypeZombie, entity.TypeHusk, entity.TypeZombieVillager:
			m.Village = t.dim.villageView
		case entity.TypePanda:
			m.SetPandaItems(t.foxItems[m])
		case entity.TypeFox:
			m.Fox.Items = t.foxItems[m]
			m.Village = t.dim.villageView
		case entity.TypeCat:
			if t.dim.chestOpen == nil {
				t.dim.chests = chestWatch{w: w}
				t.dim.chestOpen = t.dim.chests.open
			}
			t.dim.chests.clients = in.inWorld[w]
			m.ChestOpen = t.dim.chestOpen
		case entity.TypeCopperGolem:
			t.dim.golemChests.s, t.dim.golemChests.w, t.dim.golemChests.dim, t.dim.golemChests.clients = s, w, t.dim, in.inWorld[w]
			m.Chests = &t.dim.golemChests
		case entity.TypeVillager:
			m.OfferUpdater = villagerOfferUpdater{}
			m.Village = t.dim.villageView
			if t.dim.drawTrades == nil {
				dim := t.dim
				dim.drawTrades = func(m *entity.Mob) {
					if s.tradeDraws[m] == nil {
						dim.tradeDraws = append(dim.tradeDraws, s.prepareTradeDraw(w, m))
					}
				}
			}
			m.DrawTrades = t.dim.drawTrades
		}
	}
	t.dim.villageView.updateOccupied(h.herd)
	gameTime, dayTime := w.Time()
	for m, ent := range h.book {
		m.SetMetadataGameTime(gameTime)
		m.DayTime = dayTime
		m.Team, m.TeamCollision = "", entity.CollideAlways
		if in.teams != nil {
			m.Team = m.TeamWithOwner(in.teams[ent.uuidText], func(id uuid.UUID) (*entity.Mob, string) {
				for _, dim := range s.allDims() {
					if owner := dim.mobs.byUUID[id]; owner != nil {
						return owner, in.teams[dim.mobs.book[owner].uuidText]
					}
				}
				return nil, in.playerTeams[id]
			})
			m.TeamCollision = in.teamRules[m.Team]
		}
		if m.IsCreaking() {
			m.CreakingOrphaned(creakingOrphaned(w, ent))
		}
	}
	ew := t.dim.colliders[mobCollisions].reset(w, t.hulls[w], h.herd, true, nil)
	h.herd.BlocksChanged(ew, t.navChanges, &h.paths)
	var crowd *entity.PushCrowd
	if len(t.dim.vehicles.Bodies) > 0 {
		crowd = &t.dim.vehicles
	}
	var prevTargets map[*entity.Mob]int32
	if s.targetListened() {
		prevTargets = h.targetsOf()
	}
	events = h.herd.TickInto(h.events, ew, in.players[w], in.holders[w], crowd, in.stands[w], corpseMobs(h.dying), &h.paths)
	if prevTargets != nil {
		s.askTargetChanges(h, prevTargets)
	}
	for m, ent := range h.book {
		if m.TakeDamagedEvent() {
			fx.gameEvent(w, rules.GameEventEntityDamage, m.X, m.Y, m.Z, rules.GameEventContext{Mob: ent.uuid})
		}
		for _, op := range m.TakeDoorOps() {
			fx.doorOps = append(fx.doorOps, mobDoorOp{w: w, op: op})
		}
		for _, op := range m.TakeBedOps() {
			fx.bedOps = append(fx.bedOps, mobBedOp{w: w, op: op})
		}
		if len(m.MainHand.Raw) > 0 || len(m.OffHand.Raw) > 0 ||
			len(m.Worn[0].Raw) > 0 || len(m.Worn[1].Raw) > 0 || len(m.Worn[2].Raw) > 0 || len(m.Worn[3].Raw) > 0 ||
			len(m.Body.Raw) > 0 || len(m.Horse.Saddle.Raw) > 0 || len(m.Antenna.Raw) > 0 {
			probe := &t.dim.compassProbe
			*probe = lodestoneProbe{w: w, misses: probe.misses[:0]}
			tickMobCompasses(m, probe, t.dim.name)
			if len(probe.misses) > 0 {
				fx.lodestoneMobs = append(fx.lodestoneMobs, lodestoneMob{h: h, w: w, dim: t.dim.name, m: m, misses: slices.Clone(probe.misses)})
			}
		}
		if cloud := takeInk(m); cloud != nil {
			fx.inks = append(fx.inks, mobInk{w: w, kind: m.Type, cloud: cloud})
		}
		if m.LandedFall > 0 {
			fx.tramples = append(fx.tramples, mobTrample{
				w: w,
				x: m.X, y: m.Y, z: m.Z,
				width:  m.BbWidth(),
				height: m.BbHeight(),
				fall:   m.LandedFall,
				kind:   m.Type,
				uuid:   t.h.MobUUID(m),
			})
			if m.Type != entity.TypeWarden {
				sx, sy, sz := rules.StandingBlock(w, m.X, m.Y, m.Z, m.BbWidth()/2)
				fx.gameEvent(w, rules.GameEventHitGround, m.X, m.Y, m.Z, rules.GameEventContext{Mob: ent.uuid, Affected: w.BlockAt(sx, sy, sz), Sneaking: m.Crouching})
			}
			m.LandedFall = 0
		} else if m.OnGround && !m.SteppingCarefully() && world.IsTurtleEgg(w.BlockAt(rules.BlockOf(m.X), rules.BlockOf(m.Y-0.2), rules.BlockOf(m.Z))) {
			fx.tramples = append(fx.tramples, mobTrample{w: w, x: m.X, y: m.Y, z: m.Z, kind: m.Type})
		}
	}
	return events
}

func (t *mobDimTick) scheduleMovement(fx *mobEffects, in *mobTickInputs, trackedBeforeStep bool) {
	h, w := t.h, t.w
	clients, players := in.inWorld[w], in.players[w]
	broadcastPct := int(t.s.entityBroadcastRange.Load())
	near := &nearbyPlayers{n: len(clients), view: func(i int) trackingWatcher {
		c, p := clients[i], players[i]
		return trackingWatcher{c: c, x: p.X, z: p.Z, chunkRadius: c.chunkRadius()}
	}}
	defer near.release()
	for _, m := range h.herd {
		ent := h.record(m)
		if ent == nil {
			continue
		}
		if touch, ok := pufferTouchOf(w, m, ent); ok {
			fx.pufferTouches = append(fx.pufferTouches, touch)
		}
		body := mobTracker.body(ent)
		body.broadcastPct, body.broadcastRead = broadcastPct, true
		var motion mobMovement
		var mt moveTick
		if !trackedBeforeStep {
			motion.seated = ent.seated()
			mt = ent.movementTick(motion.seated)
		}
		equippedOnce := false
		var now *mobMetadataState
		nowOnce := false
		deltas := mobMetadataDeltas{ent: ent}
		var attrChanged []byte
		if a := m.Attributes(); a != nil {
			m.SyncSpeedModifiers(a)
			m.SyncEquipmentModifiers(a)
			if dirty := a.TakeDirty(); len(dirty) > 0 {
				attrChanged = attributesPayload(m.ID, dirty)
			}
		}
		for _, i := range body.watchers(near) {
			c := clients[i]
			if c.theWorld() != w {
				continue // crossed to another dimension since the snapshot
			}
			was, seen := mobSettle(&body, c, players[i].X, players[i].Z, c.chunkRadius(), &fx.sends)
			if seen {
				if !nowOnce {
					now = ent.metadataState()
					nowOnce = true
				}
				if now != was.own.meta {
					old := was.own.meta
					was.own.meta = now
					deltas.now = now
					for _, p := range deltas.from(old) {
						fx.sends = append(fx.sends, mobSend{c: c, w: w, id: p.id, data: p.data})
					}
				}
				if attrChanged != nil {
					fx.sends = append(fx.sends, mobSend{c: c, w: w, id: protocol.IDPlayUpdateAttributes, data: attrChanged})
				}
				if !equippedOnce {
					equippedOnce = true
					if ent.equipGen == 0 || ent.equipRead != m.EquipmentRevision {
						ent.equipRead = m.EquipmentRevision
						if ent.equipGen == 0 || !mobEquipmentSame(&ent.equipSeen, m) {
							ent.equipSeen = mobEquipmentNow(m)
							ent.equipGen++
						}
					}
				}
				if was.own.wornGen != ent.equipGen {
					equipped := &ent.equipSeen
					used := equipmentChanged(was.own.worn[:], equipped[:])
					was.own.worn = *equipped
					was.own.wornGen = ent.equipGen
					if len(used) > 0 {
						fx.sends = append(fx.sends, mobSend{c: c, w: w, id: protocol.IDPlayEntityEquipment,
							data: equipmentEntriesPayload(m.ID, equipped[:], used)})
					}
				}
			}
			if seen && mt.gate {
				motion.move(&body, was, c, mt, &fx.sends)
			}
		}
	}
}

func (t *mobDimTick) countCorpses(fx *mobEffects, dyingCount int) {
	h, w := t.h, t.w
	stillDying := h.dying[:0]
	for i, body := range h.dying {
		if i < dyingCount {
			body.ent.mob.TickTimers()
		}
		body.ent.mob.DeathTime++
		body.remains--
		if body.remains > 0 {
			stillDying = append(stillDying, body)
			continue
		}
		body.ent.dying = false
		fx.entityEvent(w, body.id, protocol.EntityStatusDeathPoof)
		fx.remove(w, body.id)
		fx.scoreDrops = append(fx.scoreDrops, goneMob{body.ent.uuid, plugin.RemoveDeath})
		if body.ent.mob.Creaking.TearingDown {
			fx.voiceID(w, body.ent.mob, registry.SoundEntityCreakingDeath, body.ent.mob.SoundVolume(), body.ent.mob.VoicePitch())
		}
		for _, split := range body.ent.mob.Splits() {
			fx.splits = append(fx.splits, cubeSplit{w: w, from: body.ent, split: split})
		}
		m := body.ent.mob
		minX, minY, minZ, maxX, maxY, maxZ := m.BlastBox()
		fx.triggers = append(fx.triggers, mobEffectTrigger{
			w: w, body: m,
			box: entity.NewAABB(minX, minY, minZ, maxX, maxY, maxZ).Inflate(2),
			x:   m.X, y: m.Y, z: m.Z,
			dice: m.Rand, effects: m.AllEffects(),
			killed: true, height: maxY - minY,
		})
	}
	h.dying = append(stillDying, t.corpses...)
}

func (s *Server) addVehicleHolders(in *mobTickInputs) {
	s.boatsMu.Lock()
	nb := len(s.boats)
	s.boatsMu.Unlock()
	s.minecartsMu.Lock()
	nc := len(s.minecarts)
	s.minecartsMu.Unlock()
	if nb+nc == 0 {
		return
	}
	s.lockTick(&s.mobsMu)
	held := s.heldHolderIDs()
	s.unlockTick(&s.mobsMu)
	in.heldIDs, in.heldWalked = held, true
	if len(held) == 0 {
		return
	}
	s.boatsMu.Lock()
	for _, it := range s.boats {
		if held[it.boat.ID] {
			in.holderSpans = append(in.holderSpans, holderSpan{holder: boatLeashHolder(it), w: it.w})
		}
	}
	s.boatsMu.Unlock()
	s.minecartsMu.Lock()
	for _, it := range s.minecarts {
		if held[it.cart.ID] {
			in.holderSpans = append(in.holderSpans, holderSpan{holder: minecartLeashHolder(it), w: it.w})
		}
	}
	s.minecartsMu.Unlock()
}

func (s *Server) heldHolderIDs() map[int32]bool {
	var held map[int32]bool
	for _, dim := range s.allDims() {
		for _, m := range dim.mobs.herd {
			if m.LeashHolderID != 0 {
				if held == nil {
					held = map[int32]bool{}
				}
				held[m.LeashHolderID] = true
			}
		}
	}
	return held
}

func (s *Server) addMobHolders(in *mobTickInputs) {
	held := in.heldIDs
	fresh := !in.heldWalked
	if fresh {
		held = s.heldHolderIDs()
	}
	in.heldIDs, in.heldWalked = nil, false
	var late map[int32]bool
	offer := func(m *entity.Mob, src *dimension) {
		var movement *player.Velocity
		if m.Horse.RiderID != 0 {
			if p := in.byEntityID[m.Horse.RiderID]; p != nil {
				movement = &player.Velocity{X: p.KnownVX, Y: p.KnownVY, Z: p.KnownVZ}
			}
		}
		h := mobLeashHolder(m, movement)
		for _, dst := range s.allDims() {
			h.SameLevel = dst == src
			in.holders[dst.w] = append(in.holders[dst.w], h)
		}
	}
	for _, src := range s.allDims() {
		for _, m := range src.mobs.herd {
			if !fresh && m.LeashHolderID != 0 && !held[m.LeashHolderID] {
				if late == nil {
					late = map[int32]bool{}
				}
				late[m.LeashHolderID] = true
			}
			if m.Type == entity.TypeWanderingTrader || held[m.ID] {
				offer(m, src)
			}
		}
	}
	if len(late) == 0 {
		return
	}
	for _, src := range s.allDims() {
		for _, m := range src.mobs.herd {
			if late[m.ID] && m.Type != entity.TypeWanderingTrader {
				offer(m, src)
			}
		}
	}
}

func (h *mobHerd) MobUUID(m *entity.Mob) uuid.UUID {
	if ent := h.book[m]; ent != nil {
		return ent.uuid
	}
	return uuid.Nil
}

func (s *Server) teamCollisionRules() map[string]entity.CollisionRule {
	rules, version := s.scoreboard.TeamCollisions()
	if rules == nil {
		return nil
	}
	s.collisionCache.Lock()
	defer s.collisionCache.Unlock()
	if version != s.collisionCache.version || s.collisionCache.rules == nil {
		out := make(map[string]entity.CollisionRule, len(rules))
		for name, r := range rules {
			out[name] = entity.CollisionRule(r)
		}
		s.collisionCache.version, s.collisionCache.rules = version, out
	}
	return s.collisionCache.rules
}

func corpseMobs(dying []dyingMob) []*entity.Mob {
	var out []*entity.Mob
	for _, d := range dying {
		out = append(out, d.ent.mob)
	}
	return out
}
