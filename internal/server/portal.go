package server

import (
	"github.com/google/uuid"
	"log/slog"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
)

const (
	portalCooldownTicks        = 300 // 15 s; vanilla: Entity.getDimensionChangingDelay
	projectileCooldownTicks    = 2   // vanilla: Projectile.getDimensionChangingDelay
	vehiclePortalCooldownTicks = 10  // vanilla: VehicleEntity.getDimensionChangingDelay
	playerPortalCooldownTicks  = 10  // 0.5 s; vanilla: Player.getDimensionChangingDelay
)

func (c *client) useTNT(hand, x, y, z int32) bool {
	held := c.heldItem(hand)
	if held.Empty() || (held.ItemID != int32(registry.ItemFlintAndSteel) && held.ItemID != int32(registry.ItemFireCharge)) {
		return false
	}
	w := c.theWorld()
	if registry.BlockOf(w.BlockAt(x, y, z)) != registry.BlockTnt {
		return false
	}
	if !w.TNTExplodes() {
		c.send(protocol.IDPlaySystemChat,
			systemChatPayload(protocol.Text{Translate: "block.minecraft.tnt.disabled"}, true))
		return false
	}
	if c.player.GameMode() == protocol.GameModeAdventure && !rules.CanBreakInAdventureMode(held, adventureTarget(w, x, y, z, w.BlockAt(x, y, z))) {
		return true
	}
	if !c.srv.primeTNTFrom(w, world.TNTPrime{X: x, Y: y, Z: z}, c.player.EntityID, c.player.Name, c.player.UUID) {
		return true
	}
	c.log.Info("tnt block primed", "x", x, "y", y, "z", z)
	c.setUsedBlock(w, x, y, z, airBlockState)
	c.awardUsedHeld(hand)
	if held.ItemID == int32(registry.ItemFireCharge) {
		c.spendHeld(hand)
	} else {
		c.itemUse.wear = 1
	}
	return true
}

func (c *client) useFlintAndSteel(hand, x, y, z, face int32) useOnResult {
	held := c.heldItem(hand)
	if held.Empty() || held.ItemID != int32(registry.ItemFlintAndSteel) {
		return useOnPass
	}
	return c.lightWithFire(hand, x, y, z, face, false, func() float32 {
		return 0.8 + c.srv.soundRng.Float32()*0.4
	}, registry.SoundItemFlintandsteelUse, c, func() { c.itemUse.wear = 1 })
}

func (c *client) useFireCharge(hand, x, y, z, face int32) useOnResult {
	held := c.heldItem(hand)
	if held.Empty() || held.ItemID != int32(registry.ItemFireCharge) {
		return useOnPass
	}
	return c.lightWithFire(hand, x, y, z, face, true, func() float32 {
		return (c.srv.soundRng.Float32()-c.srv.soundRng.Float32())*0.2 + 1.0
	}, registry.SoundItemFirechargeUse, nil, func() { c.spendHeld(hand) })
}

func (c *client) lightWithFire(hand, x, y, z, face int32, placeEventAtFire bool, pitch func() float32, sound registry.Sound, deaf *client, use func()) useOnResult {
	if face < 0 || int(face) >= len(protocol.FaceOffset) {
		return useOnRejected
	}
	w := c.theWorld()
	held := c.heldItem(hand).ItemID
	spend := use
	use = func() {
		c.awardItemStat(registry.StatTypeUsed, held, 1)
		spend()
	}
	play := func(x, y, z int32) {
		c.srv.broadcastSoundIDExcept(w, deaf,
			sound, protocol.SoundCategoryBlock,
			float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, pitch())

	}
	cancelled := func(bx, by, bz int32) bool { return c.pluginIgnite(bx, by, bz, placeEventAtFire) }
	if lit, ok := rules.FlintLight(w.BlockAt(x, y, z)); ok {
		if cancelled(x, y, z) {
			return useOnRejected
		}
		play(x, y, z)
		c.setUsedBlock(w, x, y, z, lit)
		c.gameEventAtCell(rules.GameEventBlockChange, x, y, z)
		use()
		return useOnConsumed
	}
	offset := protocol.FaceOffset[face]
	nx, ny, nz := x+offset[0], y+offset[1], z+offset[2]
	if state := w.BlockAt(nx, ny, nz); !world.IsKnownAirState(state) {
		return useOnRejected
	}
	placed := func() {
		if placeEventAtFire {
			c.gameEventAtCell(rules.GameEventBlockPlace, nx, ny, nz)
		} else {
			c.gameEventAtCell(rules.GameEventBlockPlace, x, y, z)
			c.placedBlockAdvancements(w, nx, ny, nz, c.heldItem(hand))
		}
	}
	if c.pluginListening(pluginruntime.BlockIgnite) && c.srv.portalFrameLit(w, nx, ny, nz) && cancelled(nx, ny, nz) {
		return useOnRejected
	}
	if c.srv.ignitePortalAt(w, nx, ny, nz) {
		play(nx, ny, nz)
		placed()
		use()
		return useOnConsumed
	}
	if !rules.FireSurvivesAt(w, nx, ny, nz) {
		return useOnRejected
	}
	if cancelled(nx, ny, nz) {
		return useOnRejected
	}
	c.srv.portalChange(w, nx, ny, nz, rules.FireStateForPlacement(w, nx, ny, nz))
	placed()
	use()
	play(nx, ny, nz)
	return useOnConsumed
}

func (c *client) useEnderEye(hand, x, y, z int32) (bool, error) {
	held := c.heldItem(hand)
	if held.Empty() || held.ItemID != int32(registry.ItemEnderEye) {
		return false, nil
	}
	w := c.theWorld()
	state := w.BlockAt(x, y, z)
	if registry.BlockOf(state) != registry.BlockEndPortalFrame || registry.StateBool(state, registry.PropEye) {
		return false, nil
	}
	eyeState, ok := registry.WithBool(state, registry.PropEye, true)
	if !ok {
		return false, nil
	}
	oldFrame := w.BlockAt(x, y, z)
	c.srv.portalChange(w, x, y, z, eyeState)
	c.srv.pushEntitiesUp(w, world.BlockChange{
		X: x, Y: y, Z: z, State: eyeState,
		PushUp: world.CollisionTop(eyeState) - world.CollisionTop(oldFrame),
	})
	c.awardUsedHeld(hand)
	if err := c.consumeHeldOutsideCreative(hand); err != nil {
		return true, err
	}
	c.useSwing = swingPredicted
	c.srv.broadcastNear(w, float64(x), float64(y), float64(z), 64,
		protocol.IDPlayWorldEvent,
		worldEvent(protocol.WorldEventEndPortalFrameFill, x, y, z, 0))
	interior, complete := rules.EndPortalInterior(w, x, y, z)
	if !complete {
		return true, nil
	}
	for _, cell := range interior {
		old := w.BlockAt(cell[0], cell[1], cell[2])
		destroyed := c.srv.destroyBlockContents(w, cell[0], cell[1], cell[2], old)
		c.srv.portalChange(w, cell[0], cell[1], cell[2], rules.EndPortalState)
		if destroyed {
			c.srv.blockDestroyed(w, cell[0], cell[1], cell[2], old)
		}
	}
	centre := interior[4]
	c.srv.tellGlobalLevelEvent(w, protocol.WorldEventEndPortalSpawn, centre[0], centre[1], centre[2], 0)
	return true, nil
}

func (s *Server) tellGlobalLevelEvent(w *world.World, event, x, y, z, data int32) {
	if !w.BoolRule(world.RuleGlobalSoundEvents) {
		s.broadcastNear(w, float64(x), float64(y), float64(z), 64,
			protocol.IDPlayWorldEvent,
			worldEvent(event, x, y, z, data))
		return
	}
	s.mu.RLock()
	recipients := make([]*client, 0, len(s.clients))
	for _, c := range s.clients {
		recipients = append(recipients, c)
	}
	s.mu.RUnlock()
	for _, c := range recipients {
		pos := c.player.Position()
		px, py, pz := pos.X, pos.Y, pos.Z
		if c.theWorld() == w {
			px, py, pz = rules.GlobalEventAt(px, py, pz, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5)
		}
		c.send(protocol.IDPlayWorldEvent,
			worldEventGlobal(event,
				rules.BlockOf(px), rules.BlockOf(py), rules.BlockOf(pz), data))
	}
}

func (s *Server) portalFrameLit(w *world.World, x, y, z int32) bool {
	_, ok := rules.LightPortal(w, w.DimensionTypeName(), x, y, z)
	return ok
}

func (s *Server) ignitePortalAt(w *world.World, x, y, z int32) bool {
	lit, ok := rules.LightPortal(w, w.DimensionTypeName(), x, y, z)
	if ok {
		if lit = s.portalWritesAllowed(w, lit, plugin.PortalFire); lit == nil {
			return false
		}
		s.writeBatch(w, lit)
		slog.Info("nether portal lit", "x", x, "y", y, "z", z)
	}
	return ok
}

func (s *Server) portalChange(w *world.World, x, y, z int32, state uint16) {
	s.writeBatch(w, []world.BlockChange{{X: x, Y: y, Z: z, State: state}})
}

// Revalidate only after a complete portal is written.
func (s *Server) writeBatch(w *world.World, changes []world.BlockChange) {
	applied := w.SetBlocks(changes)
	if len(applied) == 0 {
		return
	}
	sent := make([]world.BlockChange, len(applied))
	for i, old := range applied {
		sent[i] = world.BlockChange{X: old.X, Y: old.Y, Z: old.Z, State: w.BlockAt(old.X, old.Y, old.Z)}
	}
	s.tellSectionBlocks(w, sent)
	minX, minZ, maxX, maxZ := sent[0].X, sent[0].Z, sent[0].X, sent[0].Z
	for _, ch := range sent[1:] {
		minX, minZ = min(minX, ch.X), min(minZ, ch.Z)
		maxX, maxZ = max(maxX, ch.X), max(maxZ, ch.Z)
	}
	s.relightAreaAsync(w, minX, minZ, maxX, maxZ)
	physics := s.physicsFor(w)
	for _, old := range applied {
		changes, effects, primes := physics.NotifyChanged(old.X, old.Y, old.Z, old.State)
		for _, e := range effects {
			s.tellEffect(w, e)
		}
		for _, t := range primes {
			s.primeTNT(w, t)
		}
		s.tellBlockChanges(w, changes)
	}
}

func (s *Server) updatePortalNear(w *world.World, x, y, z int32) {
	collapsing := rules.CollapsingPortals(w, x, y, z)
	if len(collapsing) == 0 {
		return
	}
	var hooks physicsHooks
	ask := s.plugins != nil && s.plugins.Has(pluginruntime.BlockPhysics)
	if ask {
		hooks = physicsHooks{s: s, dim: s.dimensionOfWorld(w)}
	}
	for _, cell := range collapsing {
		if ask {
			state := w.BlockAt(cell[0], cell[1], cell[2])
			if !rules.IsPortalState(state) {
				continue
			}
			d := world.HookDecision{
				Kind: world.HookPhysics,
				X:    cell[0], Y: cell[1], Z: cell[2],
				Old:  state,
				From: [3]int32{x, y, z},
			}
			hooks.Decide(&d)
			if d.Cancel || w.BlockAt(cell[0], cell[1], cell[2]) != state {
				continue
			}
		}
		if cleared := rules.CollapsedPortal(w, cell[0], cell[1], cell[2]); len(cleared) > 0 {
			s.writeBatch(w, cleared)
			slog.Info("nether portal collapsed", "x", cell[0], "y", cell[1], "z", cell[2])
		}
	}
}

func (s *Server) updatePortalsNear(w *world.World, changes []world.BlockChange) {
	for _, ch := range changes {
		s.updatePortalNear(w, ch.X, ch.Y, ch.Z)
	}
}

func (s *Server) tickPortals() {
	s.mu.RLock()
	clients := make([]*client, 0, len(s.clients))
	for _, c := range s.clients {
		clients = append(clients, c)
	}
	s.mu.RUnlock()

	for _, c := range clients {
		c.tickPortal()
	}
}

func (c *client) tickPortal() {
	if cooldown := c.portalCooldown.Load(); cooldown > 0 && !c.traveling.Load() {
		c.portalCooldown.Store(cooldown - 1)
	}
	if c.player.Vitals().Dead {
		c.portalIn.Store(0)
		return
	}
	pos := c.player.Position()
	dim := c.dimension()
	prev, prevWorld := c.portalPrev, c.portalPrevWorld
	c.portalPrev, c.portalPrevWorld = pos, dim.w
	if c.portalPrevStale.Swap(false) || prevWorld != dim.w {
		prev = pos
	}
	entry, state := c.portalContact(dim.w, prev, pos)

	switch {
	case rules.IsPortalState(state):
		if c.ridingMob() {
			c.decayPortalIn()
			return
		}
		if c.player.GameMode() == protocol.GameModeSpectator {
			c.decayPortalIn()
			return
		}
		if c.vehicle.Load() == nil && !c.ridingMinecart() {
			c.srv.notePortalTouch(c, uuid.Nil, dim.w, float64(entry.X), float64(entry.Y), float64(entry.Z), state)
		}
		if c.portalCooldown.Load() > 0 {
			c.portalCooldown.Store(playerPortalCooldownTicks)
			c.decayPortalIn()
			return
		}
		needed := rules.PlayerPortalWait(c.player.GameMode(), c.ridingMinecart() || c.ridingBoat(), c.theWorld().IntRule)
		if c.portalIn.Add(1) <= needed {
			return
		}
		if !c.portalCooldown.CompareAndSwap(0, playerPortalCooldownTicks) {
			return
		}
		go c.travelByNetherPortal(dim, entry)

	case state == rules.EndPortalState:
		if c.player.GameMode() == protocol.GameModeSpectator {
			c.decayPortalIn()
			return
		}
		if c.vehicle.Load() == nil && !c.ridingMinecart() {
			c.srv.notePortalTouch(c, uuid.Nil, dim.w, float64(entry.X), float64(entry.Y), float64(entry.Z), state)
		}
		if !c.portalCooldown.CompareAndSwap(0, playerPortalCooldownTicks) {
			return
		}
		go c.travelByEndPortal(dim)

	case state == rules.EndGatewayState:
		c.srv.notePortalTouch(c, uuid.Nil, dim.w, float64(entry.X), float64(entry.Y), float64(entry.Z), state)
		c.touchEndGateway(entry.X, entry.Y, entry.Z)
	default:
		c.decayPortalIn()
	}
}

func (c *client) portalContact(w *world.World, prev, pos player.Position) (world.SpawnPos, uint16) {
	if !w.HasPortalBlocks() {
		return world.SpawnPos{}, 0
	}
	passenger := c.isPassenger()
	if passenger {
		entry := portalBlock(pos)
		var state uint16
		if it := c.vehicle.Load(); it != nil {
			c.srv.boatsMu.Lock()
			state = it.boat.PortalState(it.w)
			c.srv.boatsMu.Unlock()
		} else {
			state = w.BlockAt(entry.X, entry.Y, entry.Z)
		}
		if _, ok := rules.PortalKindOfBlock(state); ok {
			return entry, state
		}
	}
	return entity.PlayerPortalInside(w, prev, pos, c.dims(c.player.Appearance().Pose), passenger)
}

func portalBlock(pos player.Position) world.SpawnPos {
	return world.SpawnPos{X: rules.BlockOf(pos.X), Y: rules.BlockOf(pos.Y), Z: rules.BlockOf(pos.Z)}
}

func (c *client) decayPortalIn() {
	if in := c.portalIn.Load(); in > 0 {
		c.portalIn.Store(int32(rules.PortalDecay(int(in))))
	}
}

func (c *client) travelByNetherPortal(from *dimension, entry world.SpawnPos) {
	defer c.srv.portalTripsDecided.Add(1)
	if c.dimension() != from {
		return
	}
	spectator := c.player.GameMode() == protocol.GameModeSpectator
	pos := c.player.Position()
	dims := c.dims(c.player.Appearance().Pose)
	width, height := dims.Width, dims.Height
	if it := c.vehicle.Load(); it != nil {
		c.srv.boatsMu.Lock()
		if it.w == from.w {
			pos.X, pos.Y, pos.Z = it.boat.X, it.boat.Y, it.boat.Z
			entry = portalBlock(pos)
			width, height = boatTracker.portalDimensions(it)
		}
		c.srv.boatsMu.Unlock()
	}
	to, spot, exitAxis, ok := c.srv.entityPortalArrival(c, rules.PortalNether, from, pos, entry, spectator)
	if !ok {
		return
	}
	c.srv.holdArrival(to, spot)
	at := netherArrivalPosition(from.w, to.w, pos, entry, spot, width, height, true)
	turn := portalTurnAt(from.w, rules.PortalNether, entry, pos.Yaw, exitAxis)
	at.Yaw = pos.Yaw + turn
	at.Pitch = pos.Pitch
	if err := c.enterDimension(to, command.Move{Pos: at, Offset: player.Position{Yaw: turn}, RelYaw: true}, respawnNone, true); err != nil {
		c.log.Warn("nether portal travel failed", "error", err)
		c.conn.Close()
		return
	}
	c.playPortalTravel()
	c.notePortalExit(from, pos, rules.PortalNether)
}

func (c *client) notePortalExit(from *dimension, pos player.Position, kind rules.PortalKind) {
	if !c.srv.portalNoteListening(pluginruntime.EntityPortalExit) {
		return
	}
	loc := plugin.Location{World: pluginWorld{srv: c.srv, dim: from, host: c.srv.pluginAdapter},
		Pos: plugin.Vec3{X: pos.X, Y: pos.Y, Z: pos.Z}, Yaw: pos.Yaw, Pitch: pos.Pitch}
	c.srv.notePortalExit(c, uuid.Nil, loc, kind)
}

func (c *client) playPortalTravel() {
	c.send(protocol.IDPlayWorldEvent, worldEvent(protocol.WorldEventPortalTravel, 0, 0, 0, 0))
}

func (c *client) travelByEndPortal(from *dimension) {
	if !c.endTravel.CompareAndSwap(false, true) {
		return
	}
	defer c.endTravel.Store(false)
	if c.dimension() != from {
		return
	}
	if c.player.Vitals().Dead {
		return
	}
	if c.ridingMob() || c.ridingCushion() {
		return
	}
	if from.w.DimensionTypeName() == world.EndType {
		if (c.ridingBoat() || c.ridingMinecart()) && !c.player.SeenCredits() {
			return
		}
		if !c.player.SeenCredits() || c.wonGame.Load() {
			c.showEndCredits()
			return
		}
		var dest *dimension
		var at player.Position
		vehicle := c.ridingBoat() || c.ridingMinecart()
		if vehicle {
			var spot world.SpawnPos
			dest, spot = c.srv.endPortalDestination(c.dimension())
			c.srv.holdArrival(dest, spot)
			at = standingAt(spot)
		} else {
			var place respawnPlacement
			var missing bool
			place, dest, missing = c.respawnPlacement(c.spawnPoint.Load(), false)
			if missing {
				c.sendNoRespawnBlock()
			}
			at = place.position()
		}
		block := world.SpawnPos{X: rules.BlockOf(at.X), Y: rules.BlockOf(at.Y), Z: rules.BlockOf(at.Z)}
		moved, spot, allowed := c.srv.pluginPortal(c, c.player.Position(), dest, block, plugin.TeleportEndPortal)
		if !allowed {
			return
		}
		if moved != dest || spot != block {
			dest, at = moved, standingAt(spot)
		}
		left := c.player.Position()
		c.arriveAt(dest, at)
		c.notePortalExit(from, left, rules.PortalEnd)
		if vehicle {
			c.playPortalTravel()
		}
		return
	}
	c.enterEnd()
}

func (c *client) arriveAt(dest *dimension, at player.Position) {
	if dest == c.dimension() {
		c.teleport(command.Move{Pos: at})
		return
	}
	if err := c.enterDimension(dest, command.Move{Pos: at}, respawnNone, true); err != nil {
		c.log.Warn("end portal travel failed", "error", err)
		c.conn.Close()
	}
}

func (c *client) enterEnd() {
	end := c.srv.dimensionByName(world.EndName)
	spot := world.EndArrival()
	end, spot, ok := c.srv.pluginPortal(c, c.player.Position(), end, spot, plugin.TeleportEndPortal)
	if !ok {
		return
	}
	c.srv.holdArrival(end, spot)
	if end.w.DimensionTypeName() == world.EndType {
		c.srv.buildEndArrivalPlatform(end)
	}
	from, left := c.dimension(), c.player.Position()
	arrive := standingAt(spot)
	arrive.Yaw = 90
	arrive.Pitch = c.player.Position().Pitch
	if err := c.enterDimension(end, command.Move{Pos: arrive, RelPitch: true}, respawnNone, true); err != nil {
		c.log.Warn("end portal travel failed", "error", err)
		c.conn.Close()
		return
	}
	c.playPortalTravel()
	c.notePortalExit(from, left, rules.PortalEnd)
}

func (c *client) spectatorUsePortal(x, y, z int32, state uint16) (bool, error) {
	cannot := func() {
		c.send(protocol.IDPlaySystemChat, systemChatPayload(protocol.Text{Translate: "spectator.cannot_teleport", Color: "red"}, true))
	}
	switch {
	case rules.IsPortalState(state):
		from := c.dimension()
		to, spot, _, ok := c.srv.entityPortalArrival(nil, rules.PortalNether, from, c.player.Position(), world.SpawnPos{X: x, Y: y, Z: z}, true)
		if !ok {
			cannot()
			return true, nil
		}
		if !c.srv.portalEntryAllowed(to) {
			return true, nil
		}
		c.clearCamera()
		c.srv.holdArrival(to, spot)
		if err := c.enterDimension(to, command.Move{Pos: standingAt(spot)}, respawnNone, true); err != nil {
			c.log.Warn("nether portal travel failed", "error", err)
			c.conn.Close()
			return true, nil
		}
		c.playPortalTravel()
	case state == rules.EndPortalState:
		c.clearCamera()
		if c.dimension().w.DimensionTypeName() != world.EndType {
			c.enterEnd()
			return true, nil
		}
		place, dest, missing := c.respawnPlacement(c.spawnPoint.Load(), false)
		if missing {
			c.sendNoRespawnBlock()
		}
		c.arriveAt(dest, place.position())
	case registry.BlockOf(state) == registry.BlockEndGateway:
		px, py, pz, ok := c.srv.gatewayDestination(c.theWorld(), x, y, z)
		if !ok {
			cannot()
			return true, nil
		}
		c.clearCamera()
		c.teleportToGatewayExit(px, py, pz)
	default:
		return false, nil
	}
	return true, nil
}

// The body keeps ticking during the end credits. Vanilla removes it.
func (c *client) showEndCredits() {
	if !c.wonGame.CompareAndSwap(false, true) {
		return
	}
	c.dismountBoat(false)
	c.dismountCushion(false)
	c.srv.broadcastWorldExcept(c.theWorld(), c, protocol.IDPlayRemoveEntities, removeEntity(c.player))
	c.srv.forgetBodies(c)
	c.sendCombatChange(c.endCombat())
	c.player.SetSeenCredits(true)
	c.send(protocol.IDPlayGameEvent, gameEventPayload(protocol.GameEventWinGame, 0))
}

func (s *Server) buildEndArrivalPlatform(end *dimension) {
	w := end.w
	platform := world.EndArrivalPlatform()
	defer s.holdChanges(w, platform)()
	changes := platform[:0]
	for _, ch := range platform {
		old := w.BlockAt(ch.X, ch.Y, ch.Z)
		if registry.BlockOf(old) == registry.BlockOf(ch.State) || (world.IsAirState(old) && world.IsAirState(ch.State)) {
			continue
		}
		changes = append(changes, ch)
	}
	changes = s.portalWritesAllowed(w, changes, plugin.PortalEndPlatform)
	var destroyed []world.BlockChange
	for _, ch := range changes {
		old := w.BlockAt(ch.X, ch.Y, ch.Z)
		if s.destroyBlockContents(w, ch.X, ch.Y, ch.Z, old) {
			destroyed = append(destroyed, world.BlockChange{X: ch.X, Y: ch.Y, Z: ch.Z, State: old})
		}
	}
	s.writeBatch(w, changes)
	for _, d := range destroyed {
		s.blockDestroyed(w, d.X, d.Y, d.Z, d.State)
	}
}

func (s *Server) holdChanges(w *world.World, changes []world.BlockChange) (release func()) {
	chunks := make(map[world.ChunkPos]struct{})
	minY, maxY := w.MinY(), w.MinY()+w.Height()-1
	for _, ch := range changes {
		if ch.Y < minY || ch.Y > maxY {
			continue
		}
		chunks[world.ChunkPos{X: world.ChunkOf(float64(ch.X)), Z: world.ChunkOf(float64(ch.Z))}] = struct{}{}
	}
	for pos := range chunks {
		w.Acquire(pos)
	}
	return func() {
		for pos := range chunks {
			w.Release(pos)
		}
	}
}

func (s *Server) applyChanges(dim *dimension, changes []world.BlockChange) {
	if len(changes) == 0 {
		return
	}
	w := dim.w
	defer s.holdChanges(w, changes)()
	minY, maxY := w.MinY(), w.MinY()+w.Height()-1
	inBand := make([]world.BlockChange, 0, len(changes))
	for _, ch := range changes {
		if ch.Y >= minY && ch.Y <= maxY {
			inBand = append(inBand, ch)
		}
	}
	s.writeBatch(w, inBand)
}

func (s *Server) buildPortalAt(dim *dimension, at world.SpawnPos, radius int32, axis [2]int32) (world.SpawnPos, bool) {
	w := dim.w
	reach := rules.PortalSearch{At: at, Radius: radius + rules.PortalBuildMargin}
	chunks := slices.Collect(reach.Chunks())
	for range w.AcquireMany(chunks) {
	}
	defer func() {
		for _, pos := range chunks {
			w.Release(pos)
		}
	}()
	minY := w.MinY()
	maxPlaceableY := min(minY+w.Height(), minY+w.LogicalHeight()) - 1
	corner, changes, ok := rules.BuildNetherPortal(w, dim.border, at, radius, axis, minY, maxPlaceableY)
	if !ok {
		return world.SpawnPos{}, false
	}
	if changes = s.portalWritesAllowed(w, changes, plugin.PortalNetherPair); changes == nil {
		return world.SpawnPos{}, false
	}
	s.applyChanges(dim, changes)
	slog.Info("nether portal built",
		"dimension", dim.name, "x", corner.X, "y", corner.Y, "z", corner.Z)
	return corner, true
}

func (s *Server) findPortalNear(dim *dimension, at world.SpawnPos, radius int32) (world.SpawnPos, bool) {
	w := dim.w
	search := rules.PortalSearch{At: at, Radius: radius, InBorder: dim.border.ContainsBlock}
	minY, maxY := w.MinY(), w.MinY()+w.Height()-1
	for pos := range search.Chunks() {
		if !w.HasChunk(pos) {
			continue
		}
		if chunk, _ := w.Acquire(pos); chunk != nil {
			search.ScanChunk(w, pos, minY, maxY)
			w.Release(pos)
		}
	}
	return search.Found()
}

func (s *Server) portalEntryAllowed(to *dimension) bool {
	return to.name != world.NetherName || to.w.BoolRule(world.RuleAllowEnteringNether)
}

func (s *Server) endPortalDestination(from *dimension) (to *dimension, spot world.SpawnPos) {
	if from.w.DimensionTypeName() == world.EndType {
		to, spot = s.worldSpawn()
		pos := world.ChunkPos{X: world.ChunkOf(float64(spot.X)), Z: world.ChunkOf(float64(spot.Z))}
		to.w.Acquire(pos)
		spot.Y = to.w.NoLeavesHeight(spot.X, spot.Z) + 2
		to.w.Release(pos)
		return to, spot
	}
	return s.dimensionByName(world.EndName), world.EndArrival()
}

func (s *Server) entityPortalArrival(who command.Entity, kind rules.PortalKind, from *dimension, pos player.Position, entry world.SpawnPos, spectator bool) (to *dimension, spot world.SpawnPos, axis [2]int32, ok bool) {
	switch kind {
	case rules.PortalNether:
		to = s.dimensionByName(world.NetherName)
		if from.w.DimensionTypeName() == world.NetherType {
			to = s.dimensionByName(world.DimensionName)
		}
		radius := int32(rules.PortalSearchNether)
		if to.w.DimensionTypeName() != world.NetherType {
			radius = rules.PortalSearchOverworld
		}
		at := rules.NetherPortalExit(from.w.CoordinateScale()/to.w.CoordinateScale(), pos.X, pos.Y, pos.Z)
		at.X, at.Z = to.border.ClampBlock(at.X, at.Z)
		createRadius, canCreate := int32(rules.PortalBuildRadius), !spectator
		if who != nil {
			var allowed, pluginCreate bool
			if to, at, radius, createRadius, pluginCreate, allowed = s.pluginNetherPortal(who, pos, to, at, radius, createRadius); !allowed {
				return nil, world.SpawnPos{}, [2]int32{}, false
			}
			canCreate = canCreate && pluginCreate
			at.X, at.Z = to.border.ClampBlock(at.X, at.Z)
		}
		if spot, ok = s.findPortalNear(to, at, radius); !ok {
			if !canCreate {
				return nil, world.SpawnPos{}, [2]int32{}, false
			}
			sourceAxis := rules.NetherPortalAxis(from.w.BlockAt(entry.X, entry.Y, entry.Z))
			if spot, ok = s.buildPortalAt(to, at, createRadius, sourceAxis); !ok {
				slog.Warn("no room for a nether portal at the destination",
					"x", at.X, "z", at.Z, "dimension", to.name)
				return nil, world.SpawnPos{}, [2]int32{}, false
			}
		}
		if !spectator && !s.portalEntryAllowed(to) {
			return nil, world.SpawnPos{}, [2]int32{}, false
		}
		chunk := world.ChunkPos{X: world.ChunkOf(float64(spot.X)), Z: world.ChunkOf(float64(spot.Z))}
		to.w.Acquire(chunk)
		axis = rules.NetherPortalAxis(to.w.BlockAt(spot.X, spot.Y, spot.Z))
		to.w.Release(chunk)
		return to, spot, axis, true
	case rules.PortalEnd:
		to, spot = s.endPortalDestination(from)
		if from.w.DimensionTypeName() != world.EndType {
			spot.Y++
		}
		return to, spot, [2]int32{}, true
	}
	return nil, world.SpawnPos{}, [2]int32{}, false
}

func (s *Server) crossPortal(w *world.World, id int32, pos player.Position, kind rules.PortalKind,
	arrive func(to *dimension, spot world.SpawnPos, exitAxis [2]int32) (register func()), putBack func()) {
	s.crossPortalTold(w, id, pos, kind, arrive, putBack, nil)
}

func (s *Server) crossPortalTold(w *world.World, id int32, pos player.Position, kind rules.PortalKind,
	arrive func(to *dimension, spot world.SpawnPos, exitAxis [2]int32) (register func()), putBack func(), watchers *[]uuid.UUID) {
	from := s.dimensionOfWorld(w)
	exitWho, exitFrom, exiting := s.portalExitSource(w, id)
	to, spot, exitAxis, ok := s.entityPortalArrival(s.relatedByID(w, id), kind, from, pos, portalBlock(pos), false)
	if ok && kind == rules.PortalEnd {
		moved, at, allowed := s.pluginPortal(s.relatedByID(w, id), pos, to, spot, plugin.TeleportEndPortal)
		if ok = allowed; allowed && (moved != to || at != spot) {
			to, spot = moved, at
			exitAxis = rules.NetherPortalAxis(to.w.BlockAt(spot.X, spot.Y, spot.Z))
		}
		if ok && from.w.DimensionTypeName() != world.EndType && to.w.DimensionTypeName() == world.EndType {
			s.buildEndArrivalPlatform(to)
		}
	}
	var register func()
	if ok {
		register = arrive(to, spot, exitAxis)
	}
	if register == nil {
		putBack()
		return
	}
	s.holdArrival(to, spot)
	s.wakeArrivalChunk(to, spot)
	register()
	if exiting {
		s.notePortalExit(nil, exitWho.UUID(), exitFrom, kind)
	}
	s.teleportSpectatorsOf(w, id, to, standingAt(spot))
	if watchers != nil {
		s.tellWatchers(w, *watchers, []outbound{{id: protocol.IDPlayRemoveEntities, data: removeEntitiesPayload([]int32{id})}})
		return
	}
	s.broadcastWorld(w, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{id}))
}

func (k *trackedKind[B, S]) crossPortal(s *Server, b B, kind rules.PortalKind, register func(B),
	twinAt func(to *world.World, at player.Position) (B, bool), watchers *[]uuid.UUID) {
	from := k.pose(b)
	pos := player.Position{X: from.x, Y: from.y, Z: from.z, Yaw: from.yaw}
	entry := portalBlock(pos)
	s.crossPortalTold(k.world(b), k.id(b), pos, kind,
		func(to *dimension, spot world.SpawnPos, exitAxis [2]int32) func() {
			at := standingAt(spot)
			if kind == rules.PortalNether && k.portalDimensions != nil {
				width, height := k.portalDimensions(b)
				at = netherArrivalPosition(k.world(b), to.w, pos, entry, spot, width, height, k.portalCentered)
			}
			at.Yaw = from.yaw + portalTurnAt(k.world(b), kind, entry, pos.Yaw, exitAxis)
			twin, ok := twinAt(to.w, at)
			if !ok {
				slog.Error("could not carry a body across a portal", "id", k.id(b))
				return nil
			}
			return func() {
				register(twin)
				at := k.pose(twin)
				slog.Debug("body travelled through a portal", "to", to.name, "x", at.x, "y", at.y, "z", at.z)
			}
		}, func() { k.putBack(s, b) }, watchers)
}

type portalTravel[B any] struct {
	it   B
	kind rules.PortalKind
}

func (k *trackedKind[B, S]) putBack(s *Server, b B) {
	mu := k.lock(s)
	mu.Lock()
	if k.reappend != nil {
		k.reappend(s, b)
	} else {
		k.appendLocked(s, b)
		k.unfile(b)
		k.file(s, b)
	}
	mu.Unlock()
}

func (k *trackedKind[B, S]) portalStep(s *Server, gate entityGate, b B, cooldown int, gates *[]gatewayTouch, travels *[]portalTravel[B]) bool {
	p, w, portal := k.pose(b), k.world(b), k.portal(b)
	y := p.y + k.portalLift
	state, kind, due := gate.stepPortal(w, p.x, y, p.z, portal, cooldown)
	s.notePortalTouch(nil, k.uuid(b), w, p.x, y, p.z, state)
	if !due && state == rules.EndGatewayState {
		gatewayTouchAt(gates, w, p.x, y, p.z, gatewayTouch{
			mu: k.lock(s), portal: portal, cooldown: cooldown,
			move: func(to player.Position) { k.gatewayMove(s, b, to) },
		})
	}
	if !due {
		return false
	}
	k.unfile(b)
	*travels = append(*travels, portalTravel[B]{it: b, kind: kind})
	return true
}

func (k *trackedKind[B, S]) gatewayMove(s *Server, b B, to player.Position) {
	k.teleport(s, b, func() {
		if !k.dead(b) {
			k.gatewaySet(s, b, to)
		}
	})
}

func (k *trackedKind[B, S]) crossPortalStanding(s *Server, b B, kind rules.PortalKind,
	twinAt func(to *dimension, spot world.SpawnPos) B, register func(B)) {
	from := k.pose(b)
	pos := player.Position{X: from.x, Y: from.y, Z: from.z}
	var none B
	s.crossPortal(k.world(b), k.id(b), pos, kind, func(to *dimension, spot world.SpawnPos, exitAxis [2]int32) func() {
		twin := twinAt(to, spot)
		if any(twin) == any(none) {
			slog.Error("could not carry a body across a portal", "id", k.id(b))
			return nil
		}
		if k.portalYaw != nil {
			yaw := k.portalYaw(twin)
			*yaw += portalTurnAt(k.world(b), kind, portalBlock(pos), *yaw, exitAxis)
		}
		return func() { register(twin) }
	}, func() { k.putBack(s, b) })
}

func netherArrivalPosition(from, to *world.World, pos player.Position, entry, exit world.SpawnPos, width, height float64, centered bool) player.Position {
	at := entity.PortalArrivalPosition(from, to, entry, exit, [3]float64{pos.X, pos.Y, pos.Z}, width, height, centered)
	return player.Position{X: at[0], Y: at[1], Z: at[2]}
}

func portalTurnAt(w *world.World, kind rules.PortalKind, entry world.SpawnPos, yaw float32, exitAxis [2]int32) float32 {
	return rules.PortalTurn(kind, rules.NetherPortalAxis(w.BlockAt(entry.X, entry.Y, entry.Z)), exitAxis, yaw)
}

const (
	portalTicketRadius  = 3
	portalTicketTimeout = portalCooldownTicks
)

func (s *Server) holdArrival(dim *dimension, spot world.SpawnPos) {
	pos := world.ChunkPos{X: world.ChunkOf(float64(spot.X)), Z: world.ChunkOf(float64(spot.Z))}
	now, _ := dim.w.Time()
	dim.w.AddTimedTicket(pos, portalTicketRadius, now+portalTicketTimeout)
}

const portalPiglinDie = 2000

func (s *Server) portalSpawnsPiglin(dim *dimension, t world.PortalTick) {
	w := dim.w
	difficulty := w.Difficulty()
	if !spawningMonsters(w) || difficulty == 0 || w.DimensionName() != world.DimensionName {
		return
	}
	if s.levelRng.Intn(portalPiglinDie) >= int(difficulty) {
		return
	}
	s.mu.RLock()
	players := spawnPlayersOf(s.clientsLocked(), w)
	s.mu.RUnlock()
	if !chunkIsSpawning(players, world.ChunkPos{X: world.ChunkOf(float64(t.X)), Z: world.ChunkOf(float64(t.Z))}) {
		return
	}
	y := t.Y
	for registry.BlockOf(w.BlockAt(t.X, y, t.Z)) == registry.BlockNetherPortal {
		y--
	}
	if !entity.SpawnableBelow(w.BlockAt(t.X, y, t.Z), entity.TypeZombifiedPiglin) {
		return
	}
	ent := s.standMobArriving(dim, entity.TypeZombifiedPiglin, float64(t.X)+0.5, float64(y+1), float64(t.Z)+0.5,
		0, nil, false, "", true, nil)
	s.mobsMu.Lock()
	ent.portal.Cooldown = portalCooldownTicks
	if vehicle := ent.mob.Vehicle; vehicle != nil {
		if vehEnt := dim.mobs.book[vehicle]; vehEnt != nil {
			vehEnt.portal.Cooldown = portalCooldownTicks
		}
	}
	s.mobsMu.Unlock()
}
