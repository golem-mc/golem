package server

import (
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"log/slog"
	"math"
	"math/rand/v2"
	"slices"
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

func (s *Server) blockChanged(w *world.World, x, y, z int32, oldState uint16) {
	changes, effects, primes := s.physicsFor(w).NotifyChanged(x, y, z, oldState)
	s.afterBlockWake(w, x, y, z, oldState, changes, effects, primes)
}

func (s *Server) blockPlaced(w *world.World, x, y, z int32, oldState uint16) {
	changes, effects, primes := s.physicsFor(w).NotifyPlaced(x, y, z, oldState)
	s.afterBlockWake(w, x, y, z, oldState, changes, effects, primes)
}

func (s *Server) blockTemplatePlaced(w *world.World, x, y, z int32, oldState uint16) {
	changes, effects, primes := s.physicsFor(w).NotifyTemplatePlaced(x, y, z, oldState)
	s.afterBlockWake(w, x, y, z, oldState, changes, effects, primes)
}

func (s *Server) blockPlacedHooks(w *world.World, x, y, z int32, oldState uint16) {
	changes, effects, primes := s.physicsFor(w).NotifyPlacedHooks(x, y, z, oldState)
	s.afterBlockWake(w, x, y, z, oldState, changes, effects, primes)
}

func (s *Server) blockPlacedWake(w *world.World, x, y, z int32, oldState uint16) {
	changes, effects, primes := s.physicsFor(w).NotifyPlacedWake(x, y, z, oldState)
	s.finishBlockWake(w, x, y, z, oldState, changes, effects, primes, false, false, false)
}

func (s *Server) updateNeighboursOnBlockSet(w *world.World, x, y, z int32, oldState uint16) {
	changes, effects, primes := s.physicsFor(w).NotifyNeighbours(x, y, z, oldState)
	s.afterBlockWake(w, x, y, z, oldState, changes, effects, primes)
}

func (s *Server) afterBlockWake(w *world.World, x, y, z int32, oldState uint16,
	changes []world.BlockChange, effects []world.Effect, primes []world.TNTPrime) {
	s.finishBlockWake(w, x, y, z, oldState, changes, effects, primes, true, true, true)
}

func (s *Server) finishBlockWake(w *world.World, x, y, z int32, oldState uint16,
	changes []world.BlockChange, effects []world.Effect, primes []world.TNTPrime, onPlace, clients, shapes bool) {
	if onPlace && registry.BlockOf(w.BlockAt(x, y, z)) == registry.BlockFire {
		s.ignitePortalAt(w, x, y, z)
		s.emptyHivesBesideFire(w, x, y, z)
	}
	dim := s.dimensionOfWorld(w)
	if clients && !slices.Equal(world.CollisionBoxes(oldState), world.CollisionBoxes(w.BlockAt(x, y, z))) {
		dim.navChangesMu.Lock()
		dim.navChanges = append(dim.navChanges, entity.Waypoint{X: x, Y: y, Z: z})
		dim.navChangesMu.Unlock()
	}
	if v := dim.villages; v != nil {
		v.Changed(int(x), int(y), int(z), oldState, w.BlockAt(x, y, z))
	}
	if onPlace {
		s.trySpawnGolem(w, x, y, z, oldState)
	}
	for _, e := range effects {
		s.tellEffect(w, e)
	}
	s.runWakePrimes(w, primes)
	s.tellBlockChanges(w, changes)
	if shapes {
		s.updatePortalNear(w, x, y, z)
	}
}

func (s *Server) runWakePrimes(w *world.World, primes []world.TNTPrime) {
	for _, t := range primes {
		s.pendingPrimes = append(s.pendingPrimes, pendingPrime{w, t})
	}
	if s.drainingPrimes {
		return
	}
	s.drainingPrimes = true
	defer func() { s.drainingPrimes = false }()
	for len(s.pendingPrimes) > 0 {
		p := s.pendingPrimes[0]
		s.pendingPrimes = s.pendingPrimes[1:]
		s.primeTNT(p.w, p.t)
	}
}

type pendingPrime struct {
	w *world.World
	t world.TNTPrime
}

func (s *Server) physicsShapePass(w *world.World, x, y, z int32) {
	changes, effects, primes := s.physicsFor(w).ShapeUpdateNeighbors(x, y, z)
	for _, e := range effects {
		s.tellEffect(w, e)
	}
	for _, t := range primes {
		s.primeTNT(w, t)
	}
	s.tellBlockChanges(w, changes)
}

func (s *Server) survivalShapePass(w *world.World, x, y, z int32) {
	changes, effects, primes := s.physicsFor(w).SurvivalShapeUpdates(x, y, z)
	for _, e := range effects {
		s.tellEffect(w, e)
	}
	for _, t := range primes {
		s.primeTNT(w, t)
	}
	s.tellBlockChanges(w, changes)
}

func (s *Server) setBlockAndTell(w *world.World, x, y, z int32, state uint16) {
	s.writeBlock(w, x, y, z, state, nil, writeLight|writeLightAfter|writeWake)
}

// The block state must reach the client before block entity data that the flush cannot reconstruct.
func (s *Server) setBlockAndTellNow(w *world.World, x, y, z int32, state uint16) {
	s.writeBlock(w, x, y, z, state, nil, writeLight|writeLightAfter|writeWake|writeNow)
}

func (s *Server) tellEffect(w *world.World, e world.Effect) {
	s.tellEffectFrom(w, nil, e)
}

func (s *Server) tellEffectFrom(w *world.World, user *client, e world.Effect) {
	var except *client
	if e.ExcludeUser {
		except = user
	}
	if t := e.Trail; t != nil {
		s.sendParticlePayload(w, trailParticlePayload(t.X, t.Y, t.Z, t.TargetX, t.TargetY, t.TargetZ, t.Color, t.Duration, false, false), t.X, t.Y, t.Z)
	}
	if v := e.Vibration; v != nil {
		const id = protocol.ParticleVibration
		var data protocol.Buffer
		data.PutVarInt(0)
		data.PutPosition(v.DestX, v.DestY, v.DestZ)
		data.PutVarInt(int32(v.ArrivalTicks))
		s.sendParticlePayload(w, particleDataPayload(id, data.Bytes(), false, v.X, v.Y, v.Z, 0, 0, 0, 0, 1), v.X, v.Y, v.Z)
	}
	if b := e.Particles; b != nil {
		s.sendParticles(w, b.ID, b.X, b.Y, b.Z, b.SpreadX, b.SpreadY, b.SpreadZ, b.Speed, b.Count)
	}
	if e.GameEvent != registry.GameEventNone {
		var ctx rules.GameEventContext
		if e.GameEventByUser && user != nil {
			ctx = user.gameEventContext(0)
		} else if src := e.GameEventSource; src != nil {
			ctx = rules.GameEventContext{Player: src.Player, Mob: src.Mob, Sneaking: src.Sneaking}
		}
		ctx.Affected = e.GameEventAffected
		s.gameEvent(w, e.GameEvent, float64(e.X)+0.5, float64(e.Y)+0.5, float64(e.Z)+0.5, ctx)
		if e.GameEvent == registry.GameEventNoteBlockPlay && e.GameEvent.InTag(registry.GameEventTagIDAllayCanListen) {
			s.allaysHearNote(w, e.X, e.Y, e.Z)
		}
	}
	if v := e.ListenerEvent; v != nil {
		source := v.Player
		if v.Mob != uuid.Nil {
			source = v.Mob
		}
		s.offerWardenVibrations(w, v.Event, v.X, v.Y, v.Z, source, uuid.Nil, 0)
	}
	if e.CustomSound != "" || e.SoundID != registry.SoundNone {
		category := e.SoundCategory
		if category == protocol.SoundCategoryMaster {
			category = protocol.SoundCategoryBlock
		}
		x, y, z := float64(e.X)+0.5, float64(e.Y)+0.5, float64(e.Z)+0.5
		var payload []byte
		if e.SoundID != registry.SoundNone {
			payload = soundEffectIDAt(e.SoundID, category, x, y, z, e.Volume, e.Pitch)
		} else {
			payload = playSoundEffect(e.CustomSound, category, x, y, z, e.Volume, e.Pitch, rand.Int64())
		}
		s.broadcastNearExcept(w, except, x, y, z, soundRange(e.Volume), protocol.IDPlaySoundEffect, payload)

	}
	if e.Shriek != nil {
		s.tryShriek(w, e.Shriek.X, e.Shriek.Y, e.Shriek.Z, s.clientInWorld(w, e.Shriek.Player))
	}
	if e.ShriekResponse != nil {
		s.shriekRespond(w, *e.ShriekResponse)
	}
	if e.PistonPush != nil {
		s.pushByPiston(w, e.PistonPush)
	}
	if e.HasBlockAction {
		if e.BlockActionBlock == protocol.BlockBell && e.BlockAction == 1 {
			s.villagersHearBell(w, e.X, e.Y, e.Z)
			s.bellRung(w, e.X, e.Y, e.Z)
		}
		var b protocol.Buffer
		b.PutPosition(e.X, e.Y, e.Z)
		b.PutU8(e.BlockAction)
		b.PutU8(e.BlockActionData)
		b.PutVarInt(e.BlockActionBlock)
		s.broadcastBlockEvent(w, e.X, e.Y, e.Z, b.Bytes())
	}
	if e.LevelEvent != 0 {
		s.broadcastLevelEvent(w, int32(e.LevelEvent), e.X, e.Y, e.Z, e.LevelEventData)
	}
	if e.BreakDrop != 0 {
		s.rollBreakDrop(w, e)
	}
	if e.RemovedEntity != 0 {
		s.breakBlockEntity(w, e.X, e.Y, e.Z, e.RemovedEntity, true, func(_ *world.BlockEntity, spills []protocol.ItemStack) {
			s.spillContainer(w, e.X, e.Y, e.Z, spills)
		})
	}
}

func (s *Server) fillPistonPot(w *world.World, x, y, z int32, table string, seed int64, slots []protocol.ItemStack) bool {
	ctx := s.mapLootContext(w, x, y, z)
	ctx.SetBlockOrigin(x, y, z)
	ctx.BlockAt = func(dx, dy, dz int32) uint16 { return w.BlockAt(x+dx, y+dy, z+dz) }
	return s.fillLootSlots(w, x, y, z, table, seed, slots, ctx)
}

func (s *Server) rollBreakDrop(w *world.World, e world.Effect) {
	var components world.ItemComponents
	var tag func() nbt.Compound
	if e.BreakTag != nil {
		components = world.ImplicitComponentsOf(e.BreakTag)
		tag = func() nbt.Compound { return e.BreakTag }
	}
	ctx := s.breakLootContext(w, e.X, e.Y, e.Z, e.BreakDrop, nil, components, tag)
	ctx.BlockAt = func(dx, dy, dz int32) uint16 {
		if col := e.BreakColumn; col != nil && dx == 0 && dz == 0 && (dy == -1 || dy == 1) {
			return col[(dy+1)/2]
		}
		return w.BlockAt(e.X+dx, e.Y+dy, e.Z+dz)
	}
	block := registry.BlockOf(e.BreakDrop)
	for _, stack := range rules.RollLoot(rules.BlockLootTable(block), &ctx, s.lootRng) {
		s.spawnBlockDrop(w, e.X, e.Y, e.Z, stack)
	}
	if block == registry.BlockDecoratedPot {
		slots := components.Container
		if e.PotLoot != nil {
			slots = e.PotLoot[:]
		}
		s.spillContainer(w, e.X, e.Y, e.Z, slots)
	}
}

func (s *Server) primeTNT(w *world.World, t world.TNTPrime) bool {
	return s.primeTNTFrom(w, t, 0, "", uuid.Nil)
}

func (s *Server) primeTNTFrom(w *world.World, t world.TNTPrime, ownerID int32, ownerName string, ownerUUID uuid.UUID) bool {
	if !w.TNTExplodes() {
		return false
	}
	if !t.Asked && s.plugins != nil && s.plugins.Has(pluginruntime.TNTPrime) {
		if cancelled := s.pluginTNTPrime(w, t, ownerUUID); cancelled {
			return false
		}
	}
	s.spawnTNT(w, float64(t.X)+0.5, float64(t.Y), float64(t.Z)+0.5,
		entity.TNTDefaultFuse, ownerID, ownerName, ownerUUID, true)
	s.gameEvent(w, rules.GameEventPrimeFuse, float64(t.X)+0.5, float64(t.Y)+0.5, float64(t.Z)+0.5,
		rules.GameEventContext{Player: ownerUUID})
	s.broadcastSoundID(w,
		registry.SoundEntityTntPrimed, protocol.SoundCategoryBlock,
		float64(t.X)+0.5, float64(t.Y), float64(t.Z)+0.5, 1.0, 1.0)
	return true
}

// Resolve new portals before flushing block changes, then spawn falling blocks and TNT.
func (s *Server) tickPhysics(afterFilter func(*dimension)) {
	age, _ := s.world.Time()
	s.beginTouchWindows()
	defer s.endTouchWindows()
	gate := s.newEntityGate()
	for _, dim := range s.allDims() {
		s.refreshFireSpreadPlayers(dim)
		if dim.w.IsDebug() {
			continue
		}
		s.setPistonGrid(dim, true)
		changed := s.blockTickAreaChanged(dim, gate)
		filter := gate.blockFilter(dim)
		if afterFilter != nil {
			afterFilter(dim)
		}
		dim.physics.SetTickFilter(filter, changed)
		changes, falls, primes, effects := dim.physics.Tick(age)
		for _, e := range effects {
			s.tellEffect(dim.w, e)
		}
		s.physicsResults(dim, changes, falls, primes, effects)
		s.shoveOnLids(dim)
		for _, d := range dim.physics.TakeDispenses() {
			s.runDispense(dim.w, d)
		}
		if runs := dim.physics.TakeCommandRuns(); len(runs) > 0 {
			for _, r := range runs {
				s.runCommandBlock(dim.w, r)
			}
			dim.fireSpread.refreshRadius(dim.w)
		}
		for _, t := range dim.physics.TakeStructureTriggers() {
			s.runStructureTrigger(dim.w, t)
		}
		dim.physics.RecycleTickResults(changes, effects)
		s.tickRandomTicks(dim, age)
		s.setPistonGrid(dim, false)
	}
}

func (s *Server) setPistonGrid(dim *dimension, active bool) {
	setBodyPistonGrid(s, &s.mobsMu, &dim.mobs.pistonGrid, pistonMobs, active, func() bool {
		return len(dim.mobs.herd) > 0
	})
	setTrackedPistonGrid(s, &itemTracker, &dim.pistons.items, active)
	setTrackedPistonGrid(s, &orbTracker, &dim.pistons.orbs, active)
	setTrackedPistonGrid(s, &arrowTracker, &dim.pistons.arrows, active)
	setTrackedPistonGrid(s, &tntTracker, &dim.pistons.tnts, active)
	setTrackedPistonGrid(s, &fallingTracker, &dim.pistons.fallings, active)
	setTrackedPistonGrid(s, &boatTracker, &dim.pistons.boats, active)
	setTrackedPistonGrid(s, &standTracker, &dim.pistons.armorStands, active)
	setBodyPistonGrid(s, &s.fixturesMu, &dim.pistons.fixtures, pistonCushions, active, nil)
	setTrackedPistonGrid(s, &minecartTracker, &dim.pistons.minecarts, active)
	setTrackedPistonGrid(s, &endCrystalTracker, &dim.pistons.endCrystals, active)
	setTrackedPistonGrid(s, &thrownTracker, &dim.pistons.thrown, active)
	setTrackedPistonGrid(s, &fireworkTracker, &dim.pistons.fireworks, active)
	setTrackedPistonGrid(s, &eyeTracker, &dim.pistons.eyes, active)
	setTrackedPistonGrid(s, &fangsTracker, &dim.pistons.fangs, active)
	setTrackedPistonGrid(s, &mannequinTracker, &dim.pistons.mannequins, active)
}

func (s *Server) tickRandomTicks(dim *dimension, gameTime int64) {
	s.refreshRandomTickChunks(dim)
	s.randomTickChunks(dim, gameTime, dim.randomTickPositions)
}

type randomTickKey struct {
	valid                     bool
	chunkSet, forced, tickets uint64
	reach                     int32
	centres, scratch          []world.ChunkPos
	clients                   []*client
}

func (s *Server) refreshRandomTickChunks(dim *dimension) {
	k := &dim.randomTickKey
	s.mu.RLock()
	k.clients = k.clients[:0]
	for _, c := range s.clients {
		k.clients = append(k.clients, c)
	}
	s.mu.RUnlock()
	scratch := appendSimulationCentres(dim, k.clients, k.scratch[:0])
	world.SortChunkPositions(scratch)
	scratch = slices.Compact(scratch)
	k.scratch = scratch
	chunkSet, forced, tickets := dim.w.ChunkSetVersion(), dim.w.ForcedGeneration(), dim.w.TicketGeneration()
	reach := s.simulationDistance.Load()
	if k.valid && k.chunkSet == chunkSet && k.forced == forced && k.tickets == tickets &&
		k.reach == reach && slices.Equal(k.centres, scratch) {
		return
	}
	dim.randomTickPositions = filterRandomTickChunks(dim, dim.randomTickPositions[:0], dim.sortedLoadedPositions(), scratch, reach)
	k.valid, k.chunkSet, k.forced, k.tickets, k.reach = true, chunkSet, forced, tickets, reach
	k.centres = append(k.centres[:0], scratch...)
}

type blockTickAreaKey struct {
	valid            bool
	forced, tickets  uint64
	reach            int32
	centres, scratch []world.ChunkPos
}

func (s *Server) blockTickAreaChanged(dim *dimension, gate entityGate) bool {
	k := &dim.blockTickKey
	scratch := append(k.scratch[:0], gate.worlds[dim.w].centres...)
	world.SortChunkPositions(scratch)
	scratch = slices.Compact(scratch)
	k.scratch = scratch
	forced, tickets := dim.w.ForcedGeneration(), dim.w.TicketGeneration()
	if k.valid && k.forced == forced && k.tickets == tickets && k.reach == gate.reach && slices.Equal(k.centres, scratch) {
		return false
	}
	k.valid, k.forced, k.tickets, k.reach = true, forced, tickets, gate.reach
	k.centres = append(k.centres[:0], scratch...)
	return true
}

func (s *Server) randomTickSelection(dim *dimension) []world.ChunkPos {
	loaded := dim.w.AppendLoadedChunkPositions(nil)
	world.SortChunkPositions(loaded)
	return filterRandomTickChunks(dim, nil, loaded, s.simulationCentres(dim, nil), s.simulationDistance.Load())
}

func (s *Server) simulationCentres(dim *dimension, centres []world.ChunkPos) []world.ChunkPos {
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	return appendSimulationCentres(dim, clients, centres)
}

func appendSimulationCentres(dim *dimension, clients []*client, centres []world.ChunkPos) []world.ChunkPos {
	for _, c := range clients {
		if c.theWorld() != dim.w || !c.simulates() {
			continue
		}
		pos := c.player.Position()
		centres = append(centres, world.ChunkPos{X: world.ChunkOf(pos.X), Z: world.ChunkOf(pos.Z)})
	}
	return centres
}

func filterRandomTickChunks(dim *dimension, buf, loaded, centres []world.ChunkPos, reach int32) []world.ChunkPos {
	anyForced := dim.w.AnyChunkForced()
	anyTicketed := dim.w.AnyChunkTicketed()
	for _, pos := range loaded {
		if chunkRandomTicks(centres, reach, pos) || anyForced && dim.w.ChunkForced(pos) ||
			anyTicketed && dim.w.ChunkTicketed(pos) {
			buf = append(buf, pos)
		}
	}
	return buf
}

func chunkRandomTicks(centres []world.ChunkPos, reach int32, pos world.ChunkPos) bool {
	for _, c := range centres {
		if max(pos.X-c.X, c.X-pos.X, pos.Z-c.Z, c.Z-pos.Z) <= reach {
			return true
		}
	}
	return false
}

func (s *Server) randomTickChunks(dim *dimension, gameTime int64, chunks []world.ChunkPos) {
	if len(chunks) == 0 {
		return
	}
	s.rollThunder(dim, chunks)
	changes, decays := dim.physics.RandomTick(gameTime, chunks, randomTickSpeed(dim.w), snowAccumulationHeight(dim.w))
	for _, e := range dim.physics.TakeRandomEffects() {
		s.tellEffect(dim.w, e)
	}
	s.physicsResults(dim, changes, nil, nil, nil)
	for _, d := range decays {
		s.decayDrops(dim, d)
	}
	for _, h := range dim.physics.TakeTurtleHatches() {
		s.hatchTurtles(dim, h)
	}
	for _, t := range dim.physics.TakePortalTicks() {
		s.portalSpawnsPiglin(dim, t)
	}
}

func randomTickSpeed(w *world.World) int {
	speed := w.IntRule(world.RuleRandomTickSpeed)
	if speed < 0 {
		return 0
	}
	return int(speed)
}

func snowAccumulationHeight(w *world.World) int {
	return int(w.IntRule(world.RuleMaxSnowHeight))
}

func (s *Server) decayDrops(dim *dimension, d world.Decay) {
	ctx := rules.LootContext{BlockState: d.State, HasBlock: true, Level: s.lootLevelAtBlock(dim.w, d.X, d.Y, d.Z)}
	for _, stack := range rules.RollLoot(rules.BlockLootTable(registry.BlockOf(d.State)), &ctx, s.lootRng) {
		s.spawnBlockDrop(dim.w, d.X, d.Y, d.Z, stack)
	}
}

func (s *Server) physicsResults(dim *dimension, changes []world.BlockChange, falls []world.FallingSpawn, primes []world.TNTPrime, effects []world.Effect) {
	for i := range changes {
		ch := &changes[i]
		if registry.BlockOf(ch.State) == registry.BlockFire &&
			s.ignitePortalAt(dim.w, ch.X, ch.Y, ch.Z) {
			ch.State = dim.w.BlockAt(ch.X, ch.Y, ch.Z)
		}
		s.emptyHivesBesideFire(dim.w, ch.X, ch.Y, ch.Z)
	}
	s.tellBlockChanges(dim.w, changes)
	for i := range changes {
		s.reconnectShapes(dim.w, changes[i].X, changes[i].Y, changes[i].Z)
	}
	for _, c := range dim.physics.TakeRideCells() {
		s.reconnectShapes(dim.w, c[0], c[1], c[2])
	}
	s.updatePortalsNear(dim.w, changes)
	if len(falls)+len(primes) > 0 {
		s.flushBlockChanges(dim.w)
	}
	for _, f := range falls {
		s.spawnFallingBlock(dim.w, f)
	}
	for _, t := range primes {
		s.primeTNT(dim.w, t)

		slog.Debug("fire primed a tnt block", "x", t.X, "y", t.Y, "z", t.Z)
	}
	tadpoles := dim.physics.TakeTadpoleHatches()
	if len(tadpoles) > 0 {
		s.flushBlockChanges(dim.w)
	}
	for _, h := range tadpoles {
		s.hatchTadpole(dim, h)
	}
	sniffers := dim.physics.TakeSnifferHatches()
	if len(sniffers) > 0 {
		s.flushBlockChanges(dim.w)
	}
	for _, h := range sniffers {
		s.hatchSniffer(dim, h)
	}
	ghastlings := dim.physics.TakeGhastlingSpawns()
	if len(ghastlings) > 0 {
		s.flushBlockChanges(dim.w)
	}
	for _, g := range ghastlings {
		s.spawnGhastling(dim, g)
	}
}

func (s *Server) tellBlockChanges(w *world.World, changes []world.BlockChange) {
	if len(changes) == 0 {
		return
	}
	reshaped := false
	for _, ch := range changes {
		if !ch.Silent {
			w.MarkChanged(ch.X, ch.Y, ch.Z)
			reshaped = reshaped || ch.Reshaped
		}
	}
	if reshaped {
		dim := s.dimensionOfWorld(w)
		dim.navChangesMu.Lock()
		for _, ch := range changes {
			if ch.Reshaped && !ch.Silent {
				dim.navChanges = append(dim.navChanges, entity.Waypoint{X: ch.X, Y: ch.Y, Z: ch.Z})
			}
		}
		dim.navChangesMu.Unlock()
	}
	if !s.loopRunning() {
		s.flushBlockChanges(w)
	}
	s.relightChanges(w, changes)
	for _, ch := range changes {
		s.pushEntitiesUp(w, ch)
	}
}

func (s *Server) loopRunning() bool {
	s.backstopMu.RLock()
	defer s.backstopMu.RUnlock()
	return s.tickRunning
}

func (s *Server) markChanged(w *world.World, x, y, z int32) {
	w.MarkChanged(x, y, z)
	if !s.loopRunning() {
		s.flushBlockChanges(w)
	}
}

func (s *Server) flushBlockChanges(w *world.World) {
	// Take blocks first so writes queued during the light broadcast wait for the next flush.
	sections := w.TakeChanged()
	s.broadcastLight(w, w.TakeLightChanged())
	if len(sections) == 0 {
		return
	}
	scratch := sectionBlockScratches.Get().(*sectionBlockScratch)
	for i := range sections {
		sc := &sections[i]
		key := sc.Section
		if !scratch.watched(s, w, key, i == 0) {
			continue
		}
		scratch.changes = slices.Grow(scratch.changes[:0], len(sc.Cells))[:len(sc.Cells)]
		for j, c := range sc.Cells {
			x, y, z := key[0]<<4|int32(c.X), key[2]<<4|int32(c.Y), key[1]<<4|int32(c.Z)
			scratch.changes[j] = world.BlockChange{X: x, Y: y, Z: z, State: w.BlockAt(x, y, z)}
		}
		scratch.send(w, key, scratch.changes)
	}
	scratch.release()
}

func (s *Server) flushAllBlockChanges() {
	for _, dim := range s.allDims() {
		s.flushBlockChanges(dim.w)
	}
}

type bodyShove struct {
	overlaps   func(minX, minY, minZ, maxX, maxY, maxZ float64) bool
	dx, dy, dz float64
	box        [6]float64

	w *world.World

	mobs bool

	ownBoat *boatEntity
	ownCart *minecartEntity
}

func (s *Server) shoveOnLids(dim *dimension) {
	for _, l := range dim.physics.TakeShulkerShoves() {
		slab, d := entity.ShulkerLidSlab(l.Facing, l.From, l.To, l.X, l.Y, l.Z)
		s.shoveBodies(dim.w, bodyShove{overlaps: slabOverlaps(slab), box: slab, dx: d[0], dy: d[1], dz: d[2], w: dim.w, mobs: true}, false)
	}
}

func (sh bodyShove) clipped(bounds [6]float64) bodyShove {
	if sh.w != nil {
		sh.dx, sh.dy, sh.dz = entity.ClipDisplacement(sh.w, bounds, sh.dx, sh.dy, sh.dz)
	}
	return sh
}

func (s *Server) shoveBodiesBy(sh bodyShove) { s.shoveBodies(sh.w, sh, false) }

func slabOverlaps(b [6]float64) func(minX, minY, minZ, maxX, maxY, maxZ float64) bool {
	return func(minX, minY, minZ, maxX, maxY, maxZ float64) bool {
		return maxX > b[0] && minX < b[3] && maxY > b[1] && minY < b[4] && maxZ > b[2] && minZ < b[5]
	}
}

func blockShove(ch world.BlockChange) bodyShove {
	x, y, z := float64(ch.X), float64(ch.Y), float64(ch.Z)
	return bodyShove{dy: ch.PushUp, box: [6]float64{x, y, z, x + 1, y + 1 + ch.PushUp, z + 1}, overlaps: func(minX, minY, minZ, maxX, maxY, maxZ float64) bool {
		return blockOverlapsBody(ch.X, ch.Y, ch.Z, ch.State, minX, minY, minZ, maxX, maxY, maxZ)
	}}
}

func (s *Server) pushEntitiesUp(w *world.World, ch world.BlockChange) {
	if ch.PushUp == 0 {
		return
	}
	s.shoveBodies(w, blockShove(ch), true)
}

type shoveCollector func(*Server, *world.World, bodyShove, []func()) []func()

var shoveCollectors, growthShoveCollectors []shoveCollector

func init() {
	shoveCollectors = []shoveCollector{
		shoveKind(&itemTracker, nil, func(s *Server, it *itemEntity, sh bodyShove) func() {
			to := player.Position{X: it.item.X + sh.dx, Y: it.item.Y - entity.ItemHalfSize + sh.dy, Z: it.item.Z + sh.dz}
			return func() { itemTracker.teleportTo(s, it, to, "push") }
		}),
		shoveKind(&orbTracker, nil, func(s *Server, it *orbEntity, sh bodyShove) func() {
			to := player.Position{X: it.orb.X + sh.dx, Y: it.orb.Y + sh.dy, Z: it.orb.Z + sh.dz}
			return func() { orbTracker.teleportTo(s, it, to, "push") }
		}),
		shoveKind(&arrowTracker, nil, func(s *Server, it *arrowEntity, sh bodyShove) func() {
			to := player.Position{X: it.arrow.X + sh.dx, Y: it.arrow.Y + sh.dy, Z: it.arrow.Z + sh.dz}
			return func() { arrowTracker.teleportTo(s, it, to, "push") }
		}),
		shoveKind(&thrownTracker,
			func(it *thrownEntity, sh bodyShove) bool {
				return sh.w != nil && it.throwable.Kind == entity.ThrownShulkerBullet
			},
			func(s *Server, it *thrownEntity, sh bodyShove) func() {
				x, y, z := it.throwable.X+sh.dx, it.throwable.Y+sh.dy, it.throwable.Z+sh.dz
				return func() { thrownTracker.teleport(s, it, func() { it.throwable.SetPos(x, y, z) }) }
			}),
		shoveKind(&tntTracker, nil, func(s *Server, it *tntEntity, sh bodyShove) func() {
			to := player.Position{X: it.tnt.X + sh.dx, Y: it.tnt.Y + sh.dy, Z: it.tnt.Z + sh.dz}
			return func() { tntTracker.teleportTo(s, it, to, "push") }
		}),
		shoveKind(&fallingTracker, nil, func(s *Server, it *fallingEntity, sh bodyShove) func() {
			to := player.Position{X: it.fb.X + sh.dx, Y: it.fb.Y + sh.dy, Z: it.fb.Z + sh.dz}
			return func() { fallingTracker.teleportTo(s, it, to, "push") }
		}),
		shoveKind(&boatTracker,
			func(it *boatEntity, sh bodyShove) bool { return it == sh.ownBoat },
			func(s *Server, it *boatEntity, sh bodyShove) func() {
				to := player.Position{X: it.boat.X + sh.dx, Y: it.boat.Y + sh.dy, Z: it.boat.Z + sh.dz}
				yaw := it.boat.Yaw
				return func() { s.teleportBoat(it, to, yaw, "push", command.Move{}) }
			}),
		shoveKind(&minecartTracker,
			func(it *minecartEntity, sh bodyShove) bool { return it == sh.ownCart },
			func(s *Server, it *minecartEntity, sh bodyShove) func() {
				x, y, z := it.cart.X+sh.dx, it.cart.Y+sh.dy, it.cart.Z+sh.dz
				return func() { minecartTracker.teleport(s, it, func() { it.cart.SetPos(x, y, z) }) }
			}),
		shoveKind(&standTracker,
			func(ent *armorStandEntity, _ bodyShove) bool { return ent.stand.Marker },
			func(s *Server, ent *armorStandEntity, sh bodyShove) func() {
				to := player.Position{X: ent.stand.X + sh.dx, Y: ent.stand.Y + sh.dy, Z: ent.stand.Z + sh.dz, Yaw: ent.stand.Yaw}
				return func() { s.teleportArmorStand(ent, to, "push", command.Move{}) }
			}),
		shoveKind(&mannequinTracker, nil, func(s *Server, ent *mannequinEntity, sh bodyShove) func() {
			m := ent.mannequin
			to := player.Position{X: m.X + sh.dx, Y: m.Y + sh.dy, Z: m.Z + sh.dz, Yaw: m.Yaw, Pitch: m.Pitch}
			return func() { s.teleportMannequin(ent, command.Move{Pos: to}, "push") }
		}),
		shoveKind(&endCrystalTracker, nil, func(s *Server, ent *endCrystalEntity, sh bodyShove) func() {
			c := ent.crystal
			to := player.Position{X: c.X + sh.dx, Y: c.Y + sh.dy, Z: c.Z + sh.dz, Yaw: ent.look.yaw, Pitch: ent.look.pitch}
			return func() { s.teleportEndCrystal(ent, to, "push") }
		}),
		shoveKind(&eyeTracker, nil, func(s *Server, it *eyeEntity, sh bodyShove) func() {
			to := player.Position{X: it.eye.X + sh.dx, Y: it.eye.Y + sh.dy, Z: it.eye.Z + sh.dz, Yaw: it.yaw, Pitch: it.pitch}
			return func() { s.teleportEye(it, command.Move{Pos: to, DeltaX: true, DeltaY: true, DeltaZ: true}) }
		}),
		shoveKind(&fangsTracker, nil, func(s *Server, it *fangsEntity, sh bodyShove) func() {
			to := player.Position{X: it.fangs.X + sh.dx, Y: it.fangs.Y + sh.dy, Z: it.fangs.Z + sh.dz, Yaw: it.yaw, Pitch: it.pitch}
			return func() { s.teleportFangs(it, command.Move{Pos: to}) }
		}),
	}

	growthShoveCollectors = []shoveCollector{
		shoveKind(&cloudTracker, nil, func(s *Server, it *cloudEntity, sh bodyShove) func() {
			to := player.Position{X: it.cloud.X + sh.dx, Y: it.cloud.Y + sh.dy, Z: it.cloud.Z + sh.dz, Yaw: it.look.yaw, Pitch: it.look.pitch}
			return func() { cloudTracker.teleportTo(s, it, to, "push") }
		}),
		shoveKind(&fixtureTracker,
			func(ent *fixtureEntity, _ bodyShove) bool {
				return ent.kind != entity.FixtureCushion && ent.kind != entity.FixtureInteraction && ent.kind != entity.FixtureOminousItemSpawner
			},
			func(s *Server, ent *fixtureEntity, sh bodyShove) func() {
				to := player.Position{X: ent.x + sh.dx, Y: ent.y + sh.dy, Z: ent.z + sh.dz, Yaw: ent.yaw, Pitch: ent.pitch}
				return func() { s.teleportFixture(ent, to) }
			}),
	}
}

func (s *Server) shoveBodies(w *world.World, sh bodyShove, blockGrowth bool) {
	var moves []func()
	for _, collect := range shoveCollectors {
		moves = collect(s, w, sh, moves)
	}
	if blockGrowth {
		for _, collect := range growthShoveCollectors {
			moves = collect(s, w, sh, moves)
		}
		moves = s.collectPlayersToPush(w, sh, moves)
	}
	if blockGrowth || sh.mobs {
		moves = s.collectMobsToPush(w, sh, moves)
	}
	for _, move := range moves {
		move()
	}
}

func (s *Server) collectPlayersToPush(w *world.World, sh bodyShove, moves []func()) []func() {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.clients {
		if c.theWorld() != w || c.player.GameMode() == protocol.GameModeSpectator {
			continue
		}
		pos := c.player.Position()
		d := c.dims(c.player.Appearance().Pose)
		if !sh.overlaps(pos.X-d.Width/2, pos.Y, pos.Z-d.Width/2,
			pos.X+d.Width/2, pos.Y+d.Height, pos.Z+d.Width/2) {
			continue
		}
		moves = append(moves, func() {
			pos := c.player.Position()
			pos.X, pos.Y, pos.Z = pos.X+sh.dx, pos.Y+sh.dy, pos.Z+sh.dz
			c.teleport(command.Move{Pos: pos})
		})
	}
	return moves
}

func (s *Server) collectMobsToPush(w *world.World, sh bodyShove, moves []func()) []func() {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	herd := s.herdOf(w)
	herd.mobsNearBoxes([]entity.AABB{entity.NewAABB(sh.box[0], sh.box[1], sh.box[2], sh.box[3], sh.box[4], sh.box[5])}, func(m *entity.Mob) bool {
		hw := m.BbWidth() / 2
		if !sh.overlaps(m.X-hw, m.Y, m.Z-hw, m.X+hw, m.Y+m.BbHeight(), m.Z+hw) {
			return true
		}
		ent := herd.record(m)
		if ent == nil {
			return true
		}
		moved := sh
		if sh.mobs {
			moved = sh.clipped([6]float64{m.X - hw, m.Y, m.Z - hw, m.X + hw, m.Y + m.BbHeight(), m.Z + hw})
		}
		to := player.Position{X: m.X + moved.dx, Y: m.Y + moved.dy, Z: m.Z + moved.dz, Yaw: m.Yaw, Pitch: m.Pitch}
		moves = append(moves, func() {
			s.teleportMob(ent, to, to.Yaw, to.Pitch, "push")
		})
		return true
	})
	return moves
}

func shoveKind[B, S any](k *trackedKind[B, S], skip func(B, bodyShove) bool, move func(*Server, B, bodyShove) func()) shoveCollector {
	return func(s *Server, w *world.World, sh bodyShove, moves []func()) []func() {
		mu := k.lock(s)
		mu.Lock()
		defer mu.Unlock()
		visit := func(b B) bool {
			if k.dead(b) || k.world(b) != w || skip != nil && skip(b, sh) {
				return true
			}
			box := k.box(b)
			if sh.overlaps(box[0], box[1], box[2], box[3], box[4], box[5]) {
				moves = append(moves, move(s, b, sh.clipped(box)))
			}
			return true
		}
		if area, ok := chunkAreaOf(&sh.box); ok && k.chunks != nil {
			bodiesInChunks(k.chunks(s), nil, &area, visit)
		} else {
			for _, b := range *k.list(s) {
				visit(b)
			}
		}
		return moves
	}
}

type changeBox struct{ minX, minZ, maxX, maxZ int32 }

func (s *Server) relightChanges(w *world.World, changes []world.BlockChange) {
	at := make(map[[2]int32]int, len(changes))
	var boxes []changeBox
	for _, ch := range changes {
		key := [2]int32{world.ChunkOf(float64(ch.X)), world.ChunkOf(float64(ch.Z))}
		if i, ok := at[key]; ok {
			b := &boxes[i]
			b.minX, b.minZ = min(b.minX, ch.X), min(b.minZ, ch.Z)
			b.maxX, b.maxZ = max(b.maxX, ch.X), max(b.maxZ, ch.Z)
			continue
		}
		at[key] = len(boxes)
		boxes = append(boxes, changeBox{minX: ch.X, minZ: ch.Z, maxX: ch.X, maxZ: ch.Z})
	}
	s.relightBoxesAsync(w, boxes)
}

func (s *Server) tickRedstoneTouch() {
	s.beginTouchWindows()
	defer s.endTouchWindows()
	defer s.clearImpacts()
	var gate *entityGate
	for _, dim := range s.allDims() {
		p := dim.physics
		if p.ToucherMissing() {
			p.SetToucher(redstoneToucher{s: s, dim: dim})
		}
		if p.RailCartsMissing() {
			p.SetRailCartSource(railCarts{s: s, dim: dim})
		}
		if p.SpreaderMissing() {
			p.SetFireSpreader(fireSpreadChecker{dim: dim})
		}
		if p.EntityOutputMissing() {
			p.SetEntityAnalogOutput(frameAnalogOutputs{s: s, w: dim.w})
		}
		if dim.w.LoadedTouchBlocks() == 0 {
			continue
		}
		if gate == nil {
			g := s.newEntityGate()
			gate = &g
		}
		var changes []world.BlockChange
		var effects []world.Effect
		var primes []world.TNTPrime
		// Take the engine lock before entity locks and release entity locks before EntityInsideCells.
		for _, b := range s.touchBodiesOf(dim) {
			if b.holdsOnly || b.src.Player == (uuid.UUID{}) && !gate.ticks(dim.w, b.x, b.z) {
				continue
			}
			x0, x1 := int32(math.Floor(b.x-b.w/2)), int32(math.Floor(b.x+b.w/2))
			y0, y1 := int32(math.Floor(b.y)), int32(math.Floor(b.y+b.h))
			z0, z1 := int32(math.Floor(b.z-b.w/2)), int32(math.Floor(b.z+b.w/2))
			if !dim.w.TouchBlocksIn(x0, y0, z0, x1, y1, z1) {
				continue
			}
			p.EntityInsideCells(x0, y0, z0, x1, y1, z1, b.y, b.onGround, &changes, &effects, &primes)
		}
		for _, e := range effects {
			s.tellEffect(dim.w, e)
		}
		s.tellBlockChanges(dim.w, changes)
		for _, t := range primes {
			s.primeTNT(dim.w, t)
		}
	}
}

type touchBody struct {
	x, y, z, w, h float64
	living        bool
	onGround      bool
	// holdsOnly bodies are counted by a plate or tripwire but never start a press.
	holdsOnly bool

	src world.EventSource
}

func boxBody(minX, minY, minZ, maxX, maxY, maxZ float64) touchBody {
	return touchBody{x: (minX + maxX) / 2, y: minY, z: (minZ + maxZ) / 2, w: maxX - minX, h: maxY - minY}
}

// A projectile that dies on impact still counts for the plates under it on its last tick.
func (s *Server) recordImpact(w *world.World, box [6]float64, onGround bool) {
	dim := s.dimensionOfWorld(w)
	dim.impactMu.Lock()
	b := boxBody(box[0], box[1], box[2], box[3], box[4], box[5])
	b.onGround = onGround
	dim.impacts = append(dim.impacts, b)
	dim.impactMu.Unlock()
}

func (s *Server) clearImpacts() {
	for _, dim := range s.allDims() {
		dim.impactMu.Lock()
		dim.impacts = dim.impacts[:0]
		dim.impactMu.Unlock()
	}
}

type touchWindow struct {
	mu     sync.Mutex
	open   bool
	filled bool
	bodies []touchBody
}

func (t *touchWindow) begin() {
	t.mu.Lock()
	t.open, t.filled = true, false
	t.mu.Unlock()
}

func (t *touchWindow) end() {
	t.mu.Lock()
	t.open, t.filled = false, false
	t.mu.Unlock()
}

func (s *Server) beginTouchWindows() {
	for _, dim := range s.allDims() {
		dim.touch.begin()
	}
}

func (s *Server) endTouchWindows() {
	for _, dim := range s.allDims() {
		dim.touch.end()
	}
}

// Only the tick goroutine may retain the slice after the call. Refills reuse its storage.
func (s *Server) touchBodiesOf(dim *dimension) []touchBody {
	t := &dim.touch
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.open {
		return s.touchBodies(dim.w, nil)
	}
	s.fillTouchWindowLocked(dim)
	return t.bodies
}

func (s *Server) withTouchBodies(dim *dimension, fn func([]touchBody)) {
	t := &dim.touch
	t.mu.Lock()
	if !t.open {
		t.mu.Unlock()
		fn(s.touchBodies(dim.w, nil))
		return
	}
	defer t.mu.Unlock()
	s.fillTouchWindowLocked(dim)
	fn(t.bodies)
}

func (s *Server) fillTouchWindowLocked(dim *dimension) {
	t := &dim.touch
	if !t.filled {
		t.bodies = s.touchBodies(dim.w, t.bodies[:0])
		t.filled = true
	}
}

func (s *Server) touchBodies(w *world.World, bodies []touchBody) []touchBody {
	s.mu.RLock()
	for _, c := range s.clients {
		if c.theWorld() != w || c.player.GameMode() == protocol.GameModeSpectator {
			continue
		}
		pos := c.player.Position()
		d := c.dims(c.player.Appearance().Pose)
		bodies = append(bodies, touchBody{pos.X, pos.Y, pos.Z, d.Width, d.Height, true, pos.OnGround, false,
			world.EventSource{Player: c.player.UUID, Sneaking: c.player.Appearance().Sneaking}})
	}
	s.mu.RUnlock()
	lockedDo(&s.mobsMu, func() {
		dim := s.dimensionOfWorld(w)
		for _, m := range dim.mobs.herd {
			if m.Type == entity.TypeBat {
				continue
			}
			b := boxBody(m.BlastBox())
			b.living, b.onGround = true, m.OnGround
			if me := dim.mobs.record(m); me != nil {
				b.src = world.EventSource{Mob: me.uuid}
			}
			bodies = append(bodies, b)
		}
	})
	bodies = touchKind(s, &itemTracker, w, bodies, func(it *itemEntity, b *touchBody) bool {
		b.onGround = it.item.OnGround
		return true
	})
	bodies = touchKind(s, &orbTracker, w, bodies, func(it *orbEntity, b *touchBody) bool {
		b.onGround = it.orb.OnGround
		return true
	})
	bodies = touchKind(s, &arrowTracker, w, bodies, nil)
	bodies = touchKind(s, &thrownTracker, w, bodies, nil)
	bodies = touchKind(s, &bobberTracker, w, bodies, func(it *bobberEntity, b *touchBody) bool {
		b.onGround = it.hook.OnGround
		return true
	})
	bodies = touchKind(s, &fireworkTracker, w, bodies, nil)
	bodies = touchKind(s, &endCrystalTracker, w, bodies, nil)
	bodies = touchKind(s, &tntTracker, w, bodies, func(it *tntEntity, b *touchBody) bool {
		b.onGround = it.tnt.OnGround
		return true
	})
	bodies = touchKind(s, &fallingTracker, w, bodies, func(it *fallingEntity, b *touchBody) bool {
		b.onGround = it.fb.OnGround
		return true
	})
	bodies = touchKind(s, &boatTracker, w, bodies, func(it *boatEntity, b *touchBody) bool {
		b.onGround = it.boat.OnGround
		return true
	})
	bodies = touchKind(s, &minecartTracker, w, bodies, func(it *minecartEntity, b *touchBody) bool {
		b.onGround = it.cart.OnGround
		return true
	})
	bodies = touchKind(s, &standTracker, w, bodies, func(ent *armorStandEntity, b *touchBody) bool {
		b.living, b.onGround, b.holdsOnly = true, ent.stand.OnGround, ent.stand.NoGravity
		return !ent.stand.Marker
	})
	bodies = touchKind(s, &mannequinTracker, w, bodies, func(ent *mannequinEntity, b *touchBody) bool {
		b.living, b.onGround = true, ent.mannequin.OnGround
		return true
	})
	bodies = touchKind(s, &cloudTracker, w, bodies, holdOnly[*cloudEntity])
	bodies = touchKind(s, &eyeTracker, w, bodies, holdOnly[*eyeEntity])
	bodies = touchKind(s, &fangsTracker, w, bodies, holdOnly[*fangsEntity])
	bodies = touchKind(s, &fixtureTracker, w, bodies, func(ent *fixtureEntity, b *touchBody) bool {
		b.holdsOnly = true
		return ent.kind == entity.FixtureCushion
	})
	dim := s.dimensionOfWorld(w)
	dim.impactMu.Lock()
	bodies = append(bodies, dim.impacts...)
	dim.impactMu.Unlock()
	return bodies
}

func holdOnly[B any](_ B, b *touchBody) bool {
	b.holdsOnly = true
	return true
}

func touchKind[B, S any](s *Server, k *trackedKind[B, S], w *world.World, bodies []touchBody, fill func(B, *touchBody) bool) []touchBody {
	eachLive(s, k, w, func(it B) {
		box := k.box(it)
		b := boxBody(box[0], box[1], box[2], box[3], box[4], box[5])
		if fill == nil || fill(it, &b) {
			bodies = append(bodies, b)
		}
	})
	return bodies
}

type fireSpreadChecker struct{ dim *dimension }

type fireSpreadView struct {
	everywhere bool
	r2         float64
	pts        []fireSpreadPoint
}

type fireSpreadPoint struct{ x, y, z float64 }

func (s *Server) refreshFireSpreadPlayers(dim *dimension) {
	v := &dim.fireSpread
	v.refreshRadius(dim.w)
	v.pts = v.pts[:0]
	s.mu.RLock()
	for _, c := range s.clients {
		if c.theWorld() != dim.w || c.player.GameMode() == protocol.GameModeSpectator {
			continue
		}
		pos := c.player.Position()
		v.pts = append(v.pts, fireSpreadPoint{pos.X, pos.Y, pos.Z})
	}
	s.mu.RUnlock()
}

func (v *fireSpreadView) refreshRadius(w *world.World) {
	radius := w.IntRule(world.RuleFireSpread)
	v.everywhere = radius < 0
	v.r2 = float64(radius) * float64(radius)
}

func (t fireSpreadChecker) FireCanSpread(x, y, z int32) bool {
	v := &t.dim.fireSpread
	if v.everywhere {
		return true
	}
	for _, p := range v.pts {
		dx, dy, dz := p.x-float64(x), p.y-float64(y), p.z-float64(z)
		if dx*dx+dy*dy+dz*dz < v.r2 {
			return true
		}
	}
	return false
}

type copperChestViewers struct {
	s *Server
	w *world.World
}

func (v copperChestViewers) ChestViewed(x, y, z int32) bool {
	return v.s.containerOpenerCount(v.w, x, y, z) > 0
}

type sittingCatSource struct {
	s   *Server
	dim *dimension
	// held means the caller already holds mobsMu.
	held bool
}

func (c sittingCatSource) SittingCatIn(box world.Box) bool {
	if !c.held {
		c.s.mobsMu.Lock()
		defer c.s.mobsMu.Unlock()
	}
	b := [6]float64{box.MinX, box.MinY, box.MinZ, box.MaxX, box.MaxY, box.MaxZ}
	area, indexed := smallChunkArea(&b)
	found := false
	c.dim.mobs.mobsInArea(area, indexed, func(m *entity.Mob) bool {
		if m.Type != entity.TypeCat || !m.Tamable.SittingPose {
			return true
		}
		x0, y0, z0, x1, y1, z1 := m.BlastBox()
		if x1 > box.MinX && x0 < box.MaxX && y1 > box.MinY && y0 < box.MaxY &&
			z1 > box.MinZ && z0 < box.MaxZ {
			found = true
			return false
		}
		return true
	})
	return found
}

type redstoneToucher struct {
	s   *Server
	dim *dimension
}

func (t redstoneToucher) Touching(x, y, z int32) (living, all int) {
	box := world.TouchBox(x, y, z)
	t.s.withTouchBodies(t.dim, func(bodies []touchBody) {
		for _, b := range bodies {
			if t.pressesBody(box, b) {
				all++
				if b.living {
					living++
				}
			}
		}
	})
	return living, all
}

func (t redstoneToucher) Presser(x, y, z int32) (src world.EventSource) {
	box := world.TouchBox(x, y, z)
	t.s.withTouchBodies(t.dim, func(bodies []touchBody) {
		for _, b := range bodies {
			if t.pressesBody(box, b) {
				src = b.src
				return
			}
		}
	})
	return src
}

func (t redstoneToucher) Pressing(box world.Box) int {
	pressing := 0
	t.s.withTouchBodies(t.dim, func(bodies []touchBody) {
		for _, b := range bodies {
			if t.pressesBody(box, b) {
				pressing++
			}
		}
	})
	return pressing
}

func (t redstoneToucher) pressesBody(box world.Box, b touchBody) bool {
	return b.x+b.w/2 > box.MinX && b.x-b.w/2 < box.MaxX &&
		b.y+b.h > box.MinY && b.y < box.MaxY &&
		b.z+b.w/2 > box.MinZ && b.z-b.w/2 < box.MaxZ
}

func (t redstoneToucher) ArrowsIn(box world.Box) int {
	t.s.arrowsMu.Lock()
	defer t.s.arrowsMu.Unlock()
	const half = 0.25
	count := 0
	for _, a := range t.s.arrows {
		if a.w != t.dim.w || a.arrow.Dead {
			continue
		}
		ax, ay, az := a.arrow.X, a.arrow.Y, a.arrow.Z
		if ax+half > box.MinX && ax-half < box.MaxX &&
			ay+2*half > box.MinY && ay < box.MaxY &&
			az+half > box.MinZ && az-half < box.MaxZ {
			count++
		}
	}
	return count
}

type blockWritePolicy uint16

const (
	writeShape blockWritePolicy = 1 << iota
	writeEntity
	writeLight
	writeLightAfter
	writeWake
	writePlaced
	writeCrafter
	writeNow
	writeNeighborShapes
	writePlacedHooks
	commandBlockWrite = writeShape | writeEntity | writeLight | writeWake
	strictBlockWrite  = writeEntity | writeLight
)

func (s *Server) writeBlock(w *world.World, x, y, z int32, state uint16, defined map[string]string, policy blockWritePolicy) bool {
	return s.writeBlockWithUpdates(w, x, y, z, state, defined, policy, nil)
}

func (s *Server) writeBlockWithUpdates(w *world.World, x, y, z int32, state uint16, defined map[string]string, policy blockWritePolicy, updates *world.BlockUpdates) bool {
	if policy&writeShape != 0 {
		state = rules.WithDefinedProperties(rules.NeighborShapedState(w, s.levelRng, state, x, y, z), defined)
	}
	old, changed := w.SwapBlock(x, y, z, state)
	if !changed {
		return false
	}
	if policy&writeCrafter != 0 {
		s.physicsFor(w).ScheduleCrafter(x, y, z)
	}
	if updates != nil {
		s.replacePluginBlockEntity(w, x, y, z, old, state, updates.EntityEffects)
	} else if policy&writeEntity != 0 {
		s.replaceBlockEntity(w, x, y, z, old, w.BlockAt(x, y, z))
	}
	if policy&(writeLight|writeLightAfter) == writeLight {
		if !registry.SameLight(old, state) {
			s.bookRelight(w, changeBox{x &^ 15, z &^ 15, x | 15, z | 15})
		}
	}
	if policy&writeNow != 0 {
		s.broadcastBlockUpdate(w, x, y, z, state)
	} else if updates == nil || updates.Clients {
		s.markChanged(w, x, y, z)
	}
	if policy&(writeLight|writeLightAfter) == writeLight|writeLightAfter {
		s.relightAsync(w, x, z)
	}
	if updates != nil {
		s.applyBlockUpdates(w, x, y, z, old, state, *updates)
		return true
	}
	if policy&writePlacedHooks != 0 {
		s.updateNeighborShapes(w, x, y, z)
		s.blockPlacedHooks(w, x, y, z, old)
	} else if policy&(writeWake|writeNeighborShapes) == writeNeighborShapes {
		s.updateNeighborShapes(w, x, y, z)
		s.physicsShapePass(w, x, y, z)
	}
	if policy&writeWake != 0 {
		s.updateNeighborShapes(w, x, y, z)
		if policy&writePlaced != 0 {
			s.blockPlaced(w, x, y, z, old)
		} else {
			s.blockChanged(w, x, y, z, old)
		}
	}
	return true
}
