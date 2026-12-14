package server

import (
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/raid"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type dimension struct {
	name   string
	typeID int32

	here func() *dimension
	gen  world.Generator
	w    *world.World
	// Server.sleepMu guards sleepStatus.
	sleepStatus sleepCounts

	plugin bool

	genSpec world.PluginGenSpec

	folder, folderDim string
	physics           *world.Physics

	fireSpread fireSpreadView

	listCounter atomic.Uint64
	// mobsMu guards the dimension's mobs.
	mobs *mobHerd
	// Mob loot scratch belongs to the tick goroutine. Ground and view share indices.
	mobLootGround []*itemEntity
	mobLootView   []entity.LootItem
	mobLootGrid   entity.BoxGrid

	mobLootAreas []lootArea
	mobLootSeen  map[world.ChunkPos]struct{}

	spawnTuning entity.SpawnTuning
	// The tick goroutine owns collider scratch and its mover exclusions.
	colliders [collisionPassCount]mobCollisionWorld

	pistons bodyPistonGrids
	// navChangesMu is a leaf lock taken alone.
	navChangesMu sync.Mutex
	navChanges   []entity.Waypoint
	navSpare     []entity.Waypoint

	vehicles        entity.PushCrowd
	vehiclesCrammed bool

	reach chunkReach
	hulls []entity.AABB

	moverReach chunkReach
	passHulls  []entity.AABB
	// Lock order: engine, collider grid, entity.
	touch touchWindow

	impactMu sync.Mutex
	impacts  []touchBody

	sulfurLaunches []sulfurLaunchBox

	tickingBuf      []*world.BlockEntity
	spawnerBuf      []world.TrialSpawnerAt
	vaultBuf        []world.VaultAt
	hiveBuf         []world.BeehiveAt
	carriedChunkBuf []world.ChunkPos
	// Chunk positions are owned by their respective passes on the tick goroutine.
	randomTickPositions []world.ChunkPos

	randomTickKey randomTickKey

	blockTickKey      blockTickAreaKey
	spawningPositions []world.ChunkPos

	sortedLoaded        []world.ChunkPos
	sortedLoadedVersion uint64
	sortedLoadedValid   bool
	sortKeys            []uint64
	loadedChanges       []world.LoadedChange
	addedLoaded         []world.ChunkPos
	sortedSpare         []world.ChunkPos
	// Replace the map instead of mutating a filter's captured snapshot.
	forcedSet          map[world.ChunkPos]struct{}
	forcedSetGen       uint64
	forcedSetOK        bool
	spawnablePositions []entity.ChunkPos

	spawnBodies entity.SpawnBodies

	phantoms *entity.PhantomSpawner
	// mobsMu guards chests and chestOpen.
	chests    chestWatch
	chestOpen func(x, y, z int32) bool

	golemChests golemChests
	// mobsMu guards compassProbe across mob passes.
	compassProbe lodestoneProbe

	drawTrades func(*entity.Mob)
	tradeDraws []mobTradeDraw

	cats *entity.CatSpawner

	traders *entity.WanderingTraderSpawner
	patrols *entity.PatrolSpawner

	siege *entity.VillageSiege

	border *world.Border
	// raidsMu guards the dimension's raids.
	raids *raid.Raids

	dragonFight *dragonFight

	villages *rules.VillageIndex

	villageView *villageView
}

func (s *Server) dimensionByName(name string) *dimension {
	for _, d := range s.allDims() {
		if d.name == name {
			return d
		}
	}
	return s.allDims()[0]
}

func (s *Server) dimensionOfWorld(w *world.World) *dimension {
	for _, d := range s.allDims() {
		if d.w == w {
			return d
		}
	}
	return s.allDims()[0]
}

func (s *Server) dragonFightOf(w *world.World) *dragonFight {
	for _, d := range s.allDims() {
		if d.w == w {
			return d.dragonFight
		}
	}
	return nil
}

func (s *Server) makeDimensions(overworldGen world.Generator, shared sharedNether) error {
	overworld := &dimension{
		name:     world.DimensionName,
		typeID:   registry.MustID("minecraft:dimension_type", world.DimensionType),
		gen:      overworldGen,
		w:        s.world,
		phantoms: &entity.PhantomSpawner{},
		cats:     &entity.CatSpawner{},
		patrols:  &entity.PatrolSpawner{},
		siege:    &entity.VillageSiege{},
		traders:  entity.NewWanderingTraderSpawner(),
	}
	seed := s.world.SeedValue()

	netherSeed, fixture := seed, (*world.GenerationFixture)(nil)
	if shared != nil {
		netherSeed, fixture = shared(seed, s.Config.GenerateStructures)
	}
	netherGen := world.NewNetherGenerator(netherSeed)
	if !s.Config.GenerateStructures {
		netherGen.DisableStructures()
	}
	if g, ok := vanillaStemGenerator(s.packStems, world.NetherName, func(gen nbt.Compound, shape world.DimensionShape) (world.Generator, error) {
		return world.StemGenerator(gen, shape, netherSeed, s.Config.GenerateStructures)
	}).(*world.NetherGenerator); ok {
		netherGen, fixture = g, nil
	}
	netherGen.SetStructureMobFinalizer(s.structureMobFinalizer(world.NetherName))
	nether := &dimension{
		name:   world.NetherName,
		typeID: registry.MustID("minecraft:dimension_type", world.NetherType),
		gen:    netherGen,
		w:      world.NewDimensionWorld(s.levelDir, true, netherGen),
	}
	if fixture != nil {
		nether.w.GenerateFrom(fixture)
	}

	endGen := world.NewEndGenerator(seed)
	if g, ok := vanillaStemGenerator(s.packStems, world.EndName, func(gen nbt.Compound, shape world.DimensionShape) (world.Generator, error) {
		return world.StemGenerator(gen, shape, seed, s.Config.GenerateStructures)
	}).(*world.EndGenerator); ok {
		endGen = g
	}
	end := &dimension{
		name:   world.EndName,
		typeID: registry.MustID("minecraft:dimension_type", world.EndType),
		gen:    endGen,
		w:      world.NewDimensionWorld(s.levelDir, false, endGen),
	}

	dims := append([]*dimension{overworld, nether, end}, s.packDimensions(seed)...)
	s.dimsList.Store(&dims)
	for i, d := range dims {
		if s.world.IsDebug() {
			d.w.SetDebug()
		}
		if err := s.initDimension(d, i > 0); err != nil {
			return err
		}
	}
	return nil
}

// Publish a fresh snapshot whenever the dimension list changes.
func (s *Server) allDims() []*dimension {
	if l := s.dimsList.Load(); l != nil {
		return *l
	}
	return nil
}

func (s *Server) addDimension(d *dimension) {
	s.dimsMu.Lock()
	defer s.dimsMu.Unlock()
	list := append(slices.Clone(s.allDims()), d)
	s.dimsList.Store(&list)
}

func (s *Server) removeDimension(d *dimension) {
	s.dimsMu.Lock()
	defer s.dimsMu.Unlock()
	list := slices.DeleteFunc(slices.Clone(s.allDims()), func(o *dimension) bool { return o == d })
	s.dimsList.Store(&list)
}

func (s *Server) initDimension(d *dimension, followSpawn bool) error {
	if followSpawn {
		d.w.FollowSpawnOf(s.world)
	}
	if err := d.w.LoadEnvironment(); err != nil {
		return fmt.Errorf("dimension %s environment: %w", d.name, err)
	}
	d.here = func() *dimension { return d }
	d.w.SetChunkHooks(s.chunkHooksFor(d))
	d.physics = world.NewPhysics(d.w)
	d.physics.FillPistonPot = s.lootFillFor(lootOpener{})
	d.physics.SetMaxChainedNeighborUpdates(s.Config.MaxChainedNeighborUpdates)
	d.physics.SetBlockHooks(physicsHooks{s: s, dim: d})
	d.physics.SetCopperChestViewers(copperChestViewers{s: s, w: d.w})
	d.physics.SetVineSpreadRule(func() bool { return d.w.BoolRule(world.RuleSpreadVines) })
	d.mobs = newMobHerd(d.w)
	d.mobs.lootExtra = s.mobLootExtra
	d.mobs.protect = func(m *entity.Mob, death []registry.ConsumeEffect) { s.protectMob(d, m, death) }
	d.mobs.pistonPopulated = &s.pistonPopulated
	d.w.SetSaveFailureHook(s.sendLowDiskSpaceWarning)
	d.w.SetSignResolver(signResolver{s: s, w: d.w})
	d.w.SetBookResolver(bookResolver{s: s, w: d.w})
	d.border = d.w.LoadBorder(s.world)
	d.border.SetAbsoluteMax(int32(s.Config.MaxWorldSize))
	d.w.SetBorder(d.border)
	s.loadDimensionRaids(d)
	if d.w.HasEnderDragonFight() {
		d.dragonFight = s.loadDragonFight(d)
	}
	switch {
	case d.plugin:
		d.w.SetOwnLevel(s.world)
	case d.w != s.world:
		d.w.SetTimeSource(s.world)
	}
	return d.w.SetSaveFormat(s.Config.RegionFileCompression, s.Config.SyncChunkWrites)
}

type sharedNether func(levelSeed int64, structures bool) (seed int64, fixture *world.GenerationFixture)

func (c *client) dimension() *dimension {
	return c.dim.Load()
}

func (c *client) theWorld() *world.World {
	return c.dim.Load().w
}

func (s *Server) dimensionPayloads(b *protocol.Buffer) {
	b.PutVarInt(int32(len(s.allDims())))
	for _, d := range s.allDims() {
		b.PutString(d.name)
	}
}

func respawnPayload(dim *dimension, w *world.World, v player.Vitals, kept byte, portalCooldown int32) []byte {
	var b protocol.Buffer
	b.PutVarInt(dim.typeID)
	b.PutString(dim.name)
	putSpawnInfo(&b, w, v)
	b.PutVarInt(portalCooldown)
	b.PutVarInt(dim.w.SeaLevel())
	b.PutU8(kept)
	return b.Bytes()
}

func putSpawnInfo(b *protocol.Buffer, w *world.World, v player.Vitals) {
	b.PutI64(rules.ObfuscateSeed(w.SeedValue()))
	b.PutVarInt(int32(v.GameMode))
	if v.HasPreviousGameMode {
		b.PutVarInt(int32(v.PreviousGameMode) + 1)
	} else {
		b.PutVarInt(0)
	}
	b.PutBool(w.IsDebug()) // debug world
	b.PutBool(w.IsFlat())  // superflat world, the overworld's answer for every dimension
	b.PutBool(v.LastDeath.Set)
	if v.LastDeath.Set {
		b.PutString(v.LastDeath.Dimension)
		b.PutPosition(v.LastDeath.X, v.LastDeath.Y, v.LastDeath.Z)
	}
}

func standingAt(spot world.SpawnPos) player.Position {
	return player.Position{X: float64(spot.X) + 0.5, Y: float64(spot.Y), Z: float64(spot.Z) + 0.5}
}

type respawnKind uint8

const (
	respawnNone respawnKind = iota
	respawnDeath
	respawnCredits
)

func (c *client) enterDimension(dim *dimension, move command.Move, respawn respawnKind, asPassenger bool) error {
	if dim == c.dimension() {
		return nil
	}
	if !c.traveling.CompareAndSwap(false, true) {
		return nil
	}
	defer c.traveling.Store(false)
	return c.enterDimensionHeld(dim, move, respawn, asPassenger)
}

func (c *client) enterDimensionHeld(dim *dimension, move command.Move, respawn respawnKind, asPassenger bool) error {
	old := c.dimension()
	// Plugin callbacks must run before the dimension switch holds the writer.
	tree := c.commandTreePacket(c.PermLevel())

	c.clearCamera()

	if err := c.closeWindows(false, true, false); err != nil {
		c.log.Debug("closing the window of a travelling player failed", "error", err)
	}
	c.stopUsingItem()
	if asPassenger {
		if it := c.vehicle.Load(); it != nil {
			c.srv.moveBoatWithRiders(it, dim, move)
		} else {
			c.dismountBoat(false)
		}
		c.dismountCushion(false)
		if it := c.minecart.Load(); it != nil {
			c.srv.moveMinecartWithRider(it, dim, move.Pos)
		} else {
			c.dismountMinecart(false)
		}
	} else {
		c.leaveVehicleForTeleport()
	}
	c.resetDig()

	c.stopChunkSender()
	c.forgetChunks(nil)

	// Remove the body from the previous dimension before switching its world.
	c.srv.broadcastWorldExcept(old.w, c, protocol.IDPlayRemoveEntities, removeEntity(c.player))

	left := point(c.player.Position())
	positionSync := c.placeAtMove(move)
	release, err := c.switchDimension(dim)
	release = sync.OnceFunc(release)
	defer release()
	if err != nil {
		return err
	}
	c.srv.updateSleepingPlayerList()
	if respawn != respawnNone {
		c.srv.clearWatchersOf(c)
		// Reset the respawn body after switching worlds so ticks cannot see it alive in the old one.
		c.resetRespawnBody(move.Pos, respawn)
	}
	// Store the destination before a tick can recheck the player's world.
	c.srv.forgetObserver(c)
	c.srv.forgetWaypoints(c, old.w)

	c.srv.appendToLevel(c)
	if respawn == respawnNone {
		c.changedDimensionAdvancements(old.name, dim.name)
		c.netherTravelAdvancements(old.name, dim.name, left)
	}

	kept := byte(0x03)
	cooldown := c.portalCooldown.Load()
	if respawn != respawnNone {
		kept = 0
		if respawn == respawnCredits {
			kept = 0x01
		}
		cooldown = 0
		if err := c.sendAbilities(); err != nil {
			return err
		}
	}
	if err := c.writePacket(protocol.IDPlayRespawn, "respawn", respawnPayload(dim, c.srv.world, c.player.Vitals(), kept, cooldown)); err != nil {
		return err
	}
	if respawn != respawnNone {
		if err := c.writePacket(protocol.IDPlaySyncPosition, "synchronize player position", positionSync); err != nil {
			return err
		}
		if err := c.sendDifficulty(); err != nil {
			return err
		}
		if err := c.sendExperience(); err != nil {
			return err
		}
		if err := c.sendActiveEffects(); err != nil {
			return err
		}
		if err := c.sendPostEffects(); err != nil {
			return err
		}
		if err := c.sendInitializeBorder(); err != nil {
			return err
		}
		if err := c.sendUpdateTime(); err != nil {
			return err
		}
		if err := c.sendSpawnPosition(); err != nil {
			return err
		}
		if err := c.sendWeather(dim.w); err != nil {
			return err
		}
		if respawn == respawnDeath {
			c.player.ResetAttributes()
		}
		if err := c.writePacket(protocol.IDPlayGameEvent, "game event", gameEventStartWaitingPayload()); err != nil {
			return err
		}
		if err := c.sendOpLevel(); err != nil {
			return err
		}
		if err := c.writePacket(protocol.IDPlayCommands, "commands", tree); err != nil {
			return err
		}
	} else {
		if err := c.sendDifficulty(); err != nil {
			return err
		}
		if err := c.sendOpLevel(); err != nil {
			return err
		}
		if err := c.writePacket(protocol.IDPlayCommands, "commands", tree); err != nil {
			return err
		}
		if change := c.endCombat(); change.Ended {
			if err := c.writePacket(protocol.IDPlayCombatEnd, "combat end", combatEndPayload(change.Duration)); err != nil {
				return err
			}
		}
		if err := c.writePacket(protocol.IDPlaySyncPosition, "synchronize player position", positionSync); err != nil {
			return err
		}
		if err := c.sendAbilities(); err != nil {
			return err
		}
		if err := c.sendInitializeBorder(); err != nil {
			return err
		}
		if err := c.sendUpdateTime(); err != nil {
			return err
		}
		if err := c.sendSpawnPosition(); err != nil {
			return err
		}
		if err := c.sendWeather(dim.w); err != nil {
			return err
		}
		if err := c.writePacket(protocol.IDPlayGameEvent, "game event", gameEventStartWaitingPayload()); err != nil {
			return err
		}
	}
	if err := c.sendClientRules(old.w, dim.w); err != nil {
		return err
	}

	if err := c.writePacket(protocol.IDPlayContainerContent, "set container content", c.playerInventoryPayload()); err != nil {
		return err
	}
	if err := c.sendHeldItem(); err != nil {
		return err
	}
	if respawn != respawnNone {
		if err := c.introduceAttributes(); err != nil {
			return err
		}
		if err := c.writeHealth(); err != nil {
			return err
		}
	} else {
		if err := c.sendActiveEffects(); err != nil {
			return err
		}
		if err := c.sendPostEffects(); err != nil {
			return err
		}
		if err := c.writeHealth(); err != nil {
			return err
		}
		if err := c.sendExperience(); err != nil {
			return err
		}
	}

	if err := c.sendWorldEntities(false); err != nil {
		return err
	}
	if respawn == respawnDeath {
		if payload := c.anchorDepletePayload(); payload != nil {
			if err := c.writePacket(protocol.IDPlaySoundEffect, "respawn anchor deplete", payload); err != nil {
				return err
			}
		}
	}

	c.resetEquipSent()
	c.srv.broadcastBodyWorldExcept(dim.w, c, playerPairing(c.player, spawnPlayer(c.player)), true)
	c.sendIn(dim.w, protocol.IDPlayEntityMetadata, playerMetadata(c.player, true))
	c.srv.recordBody(dim.w, c)
	c.trackMu.Lock()
	c.tracked = track(move.Pos)
	c.trackMu.Unlock()

	release()
	if respawn == respawnNone {
		c.srv.teleportSpectatorsWith(c, dim, command.Move{Pos: c.player.Position()})
	}

	c.startChunkSender()
	c.sendChunksAsync()
	c.pluginChangedWorld(old)

	c.log.Info("player entered dimension",
		"dimension", dim.name, "x", move.Pos.X, "y", move.Pos.Y, "z", move.Pos.Z, "respawn", respawn != respawnNone)
	return nil
}

func gameEventStartWaitingPayload() []byte {
	var b protocol.Buffer
	b.PutU8(protocol.GameEventStartWaitingForChunks)
	b.PutF32(0)
	return b.Bytes()
}

func (c *client) sendClientRules(old, dst *world.World) error {
	if v := dst.BoolRule(world.RuleImmediateRespawn); v != old.BoolRule(world.RuleImmediateRespawn) {
		val := float32(0)
		if v {
			val = 1
		}
		if err := c.writePacket(protocol.IDPlayGameEvent, "game event", gameEventPayload(protocol.GameEventImmediateRespawn, val)); err != nil {
			return err
		}
	}
	if v := dst.BoolRule(world.RuleLimitedCrafting); v != old.BoolRule(world.RuleLimitedCrafting) {
		val := float32(0)
		if v {
			val = 1
		}
		if err := c.writePacket(protocol.IDPlayGameEvent, "game event", gameEventPayload(protocol.GameEventLimitedCrafting, val)); err != nil {
			return err
		}
	}
	if v := dst.BoolRule(world.RuleReducedDebug); v != old.BoolRule(world.RuleReducedDebug) {
		status := protocol.EntityStatusReducedDebugOff
		if v {
			status = protocol.EntityStatusReducedDebugOn
		}
		if err := c.writePacket(protocol.IDPlayEntityEvent, "entity event", entityEventPayload(c.player.EntityID, uint8(status))); err != nil {
			return err
		}
	}
	return nil
}

func (dim *dimension) sortedLoadedPositions() []world.ChunkPos {
	version := dim.w.ChunkSetVersion()
	if dim.sortedLoadedValid && dim.sortedLoadedVersion == version {
		return dim.sortedLoaded
	}
	if dim.sortedLoadedValid {
		var changes []world.LoadedChange
		var cur uint64
		var ok bool
		if changes, cur, ok = dim.w.LoadedChangesSince(dim.sortedLoadedVersion, dim.loadedChanges[:0]); ok {
			dim.loadedChanges = changes
			dim.mergeLoadedChanges(changes)
			dim.sortedLoadedVersion = cur
			return dim.sortedLoaded
		}
	}
	// The loaded set is a map, so a fixed order keeps seeded passes reproducible.
	dim.sortedLoaded = dim.w.AppendLoadedChunkPositions(dim.sortedLoaded[:0])
	dim.sortKeys = world.SortChunkPositionsWith(dim.sortedLoaded, dim.sortKeys)
	dim.sortedLoadedVersion, dim.sortedLoadedValid = version, true
	return dim.sortedLoaded
}

func (dim *dimension) mergeLoadedChanges(changes []world.LoadedChange) {
	final := make(map[world.ChunkPos]bool, len(changes))
	for _, c := range changes {
		final[c.Pos] = c.Loaded
	}
	added := dim.addedLoaded[:0]
	for pos, loaded := range final {
		if loaded {
			added = append(added, pos)
		}
	}
	dim.sortKeys = world.SortChunkPositionsWith(added, dim.sortKeys)
	dim.addedLoaded = added
	out := slices.Grow(dim.sortedSpare[:0], len(dim.sortedLoaded)+len(added))
	for _, pos := range dim.sortedLoaded {
		for len(added) > 0 && chunkPosLess(added[0], pos) {
			out = append(out, added[0])
			added = added[1:]
		}
		if _, changed := final[pos]; !changed {
			out = append(out, pos)
		}
	}
	out = append(out, added...)
	dim.sortedSpare, dim.sortedLoaded = dim.sortedLoaded, out
}

func chunkPosLess(a, b world.ChunkPos) bool {
	return a.X < b.X || a.X == b.X && a.Z < b.Z
}

func (dim *dimension) forcedMembers() map[world.ChunkPos]struct{} {
	// Read before the snapshot: a change in between only costs a rebuild next time.
	gen := dim.w.ForcedGeneration()
	if dim.forcedSetOK && dim.forcedSetGen == gen {
		return dim.forcedSet
	}
	var set map[world.ChunkPos]struct{}
	if list := dim.w.ForcedChunks(); len(list) > 0 {
		set = make(map[world.ChunkPos]struct{}, len(list))
		for _, c := range list {
			set[c] = struct{}{}
		}
	}
	dim.forcedSet, dim.forcedSetGen, dim.forcedSetOK = set, gen, true
	return set
}
