package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type mobEffects struct {
	protection mobProtection
	moves      []mobMove

	pufferTouches []pufferTouch
	dragonDeaths  []dragonDeathEffect
	lodestoneMobs []lodestoneMob

	gateways []gatewayTouch

	raiderDeaths []raiderDeath

	releases []mobSeatRelease

	loaded     wakeResult
	departures []departure
	travels    []mobPortalTravel

	written map[*world.World]map[world.ChunkPos]struct{}

	births []mobBirth
	sends  []mobSend

	horseEvents []horseNews
	inks        []mobInk
	turtleEggs  []turtleEgg
	stompedEggs []turtleEgg
	frogspawns  []frogspawn
	eggs        []mobEgg

	leashDrops []mobLeashDrop
	deaths     []mobDrops

	deathNotes []mobDeathNote

	scoreDrops []goneMob

	petDeaths    []petDeath
	xpDrops      []mobXpDrop
	strikes      []mobStrike
	contacts     []mobContact
	blazeShots   []blazeShot
	breezeShots  []blazeShot
	spits        []mobProjectileShot
	snowballs    []mobProjectileShot
	ghastShots   []ghastShot
	standRams    []standRam
	roars        []ravagerRoar
	dragonSweeps []dragonSweep
	dragonShots  []ghastShot

	witherSpawns []witherSpawnSound
	witherShots  []witherShot
	witherBars   []witherBarView
	darkness     []wardenDarkness
	vibrations   []wardenVibrationSend
	gameEvents   []mobGameEvent
	curses       []elderCurse
	horns        []goatHorn

	axolotlSupport []*client
	dolphinGrace   []*client
	blinded        []*client

	tradeDraws []mobTradeDraw

	resends    []*mobEntity
	throws     []piglinThrow
	tramples   []mobTrample
	grazes     []mobGraze
	raids      []mobGraze
	berryPicks []mobBerryPick
	snowMelts  []mobGraze

	blockTakes []mobBlockMove
	farming    []mobFarm

	breaks        []mobBlockBreak
	smashes       []witherSmash
	roses         []witherRose
	acts          []mobAct
	golems        []mobGolemRequest
	shoulders     []mobShoulder
	doorOps       []mobDoorOp
	bedOps        []mobBedOp
	cauldrons     []mobGraze
	located       []mobLocated
	sculkSteps    []mobSculkStep
	oreTouches    []mobGraze
	snowTrail     []mobGraze
	infests       []mobInfest
	blasts        []blast
	creeperClouds []creeperCloud
	shots         []mobShot
	bullets       []shulkerShot
	copies        []shulkerShot
	shoves        []bodyShove
	potions       []mobPotionThrow

	removals map[*world.World][]int32

	mountNews  []seatNews
	splits     []cubeSplit
	converts   []mobConversion
	traps      []skeletonTrap
	statues    []copperStatue
	chestLids  []chestLid
	chestSyncs []chestLid
	hiveStays  []hiveStay
	cropGrowth []cropGrow
	calls      []reinforcementCall
	fangCasts  []fangsCast
	vexCalls   []vexSummon
	triggers   []mobEffectTrigger

	villagerSignals []villagerSignal

	creakingHurts []creakingHurtCall
}

func newMobEffects(s *Server) mobEffects {
	return mobEffects{
		removals: make(map[*world.World][]int32),
		written:  make(map[*world.World]map[world.ChunkPos]struct{}, len(s.allDims())),
	}
}

type mobGameEvent struct {
	w       *world.World
	event   rules.GameEvent
	x, y, z float64
	context rules.GameEventContext
}

func (fx *mobEffects) gameEvent(w *world.World, event rules.GameEvent, x, y, z float64, context rules.GameEventContext) {
	fx.gameEvents = append(fx.gameEvents, mobGameEvent{w: w, event: event, x: x, y: y, z: z, context: context})
}

func (fx *mobEffects) voiceHolder(w *world.World, m *entity.Mob, sound protocol.SoundHolder, volume, pitch float32) {
	if send, ok := mobVoiceSend(w, m, sound, volume, pitch); ok {
		fx.sends = append(fx.sends, send)
	}
}

func (fx *mobEffects) voiceID(w *world.World, m *entity.Mob, sound registry.Sound, volume, pitch float32) {
	if send, ok := mobVoiceIDSend(w, m, sound, volume, pitch); ok {
		fx.sends = append(fx.sends, send)
	}
}

func (fx *mobEffects) entityEvent(w *world.World, id int32, status uint8) {
	fx.sends = append(fx.sends, mobSend{w: w, id: protocol.IDPlayEntityEvent,
		data: entityEventPayload(id, status)})
}

func (fx *mobEffects) levelEvent(w *world.World, event, x, y, z, data int32) {
	fx.sends = append(fx.sends, mobSend{w: w, id: protocol.IDPlayWorldEvent,
		data: worldEvent(event, x, y, z, data),
		near: true, x: float64(x), y: float64(y), z: float64(z), radius: levelEventRange})
}

type mobProtection []func()

func (p mobProtection) tell() {
	for _, send := range p {
		send()
	}
}

// Take under mobsMu and deliver after the hit's locks are released.
func (s *Server) takeMobProtection() mobProtection {
	p := s.mobProtection
	s.mobProtection = nil
	return p
}

func (s *Server) unlockMobDamage() {
	p := s.takeMobProtection()
	s.mobsMu.Unlock()
	p.tell()
}

func (s *Server) protectMob(dim *dimension, m *entity.Mob, death []registry.ConsumeEffect) {
	ent := dim.mobs.record(m)
	tells := s.mobProtection
	if m.TakeDamagedEvent() {
		x, y, z := m.X, m.Y, m.Z
		tells = append(tells, func() {
			s.gameEvent(dim.w, rules.GameEventEntityDamage, x, y, z, rules.GameEventContext{Mob: ent.uuid})
		})
	}
	for i := range death {
		result := rules.ConsumeOn(m, death[i:i+1], m.Rand.Float32)
		if len(result.Changes) > 0 {
			tell := mobEffectTellOf(ent, result.Changes)
			tells = append(tells, func() { s.tellSplashMob(dim.w, tell) })
		}
		applyConsumeWorldEffects(result.WorldActions, func(diameter float32, directional bool) {
			tells = s.teleportProtectedMob(dim, ent, diameter, directional, tells)
		}, func(sound protocol.SoundHolder) {
			x, y, z, category := m.X, m.Y, m.Z, mobVoiceCategory(m)
			tells = append(tells, func() { s.playConsumeSound(dim.w, sound, category, x, y, z) })
		})
	}
	s.mobProtection = append(tells, func() {
		s.broadcastWorld(dim.w, protocol.IDPlayEntityEvent, entityEventPayload(m.ID, protocol.EntityStatusTotem))
	})
}

func (s *Server) teleportProtectedMob(dim *dimension, ent *mobEntity, diameter float32, directional bool, tells mobProtection) mobProtection {
	m, w := ent.mob, dim.w
	var space entity.World = w
	for attempt := range rules.RandomTeleportAttempts {
		target, loaded := rules.RandomTeleportTarget(w, m.X, m.Y, m.Z, diameter, m.Rand)
		if attempt == 0 {
			tells = s.dismountProtectedMob(ent, tells)
			if collisions := &dim.colliders[mobCollisions]; len(collisions.Boxes) > 0 {
				// Preserve the collision view of a mob whose movement caused this hit.
				view := *collisions
				view.skip, view.riders = nil, nil
				space = view.ForMob(m)
			}
		}
		from := player.Position{X: m.X, Y: m.Y, Z: m.Z}
		if !loaded || !m.LandTeleport(space, target.X, target.Y, target.Z, registry.TagIDConsumableDoesNotTeleportTo) {
			continue
		}
		m.FallDistance, m.ImpulseContextResetGraceTime = 0, 0
		ent.teleported = true
		dim.mobs.pistonGrid.built = false
		to := player.Position{X: m.X, Y: m.Y, Z: m.Z}
		kind := m.Type
		tells = append(tells, func() {
			s.broadcastWorld(w, protocol.IDPlayEntityEvent, entityEventPayload(m.ID, protocol.EntityStatusTeleportParticles))
			s.gameEvent(w, rules.GameEventTeleport, from.X, from.Y, from.Z, rules.GameEventContext{Mob: ent.uuid})
			s.tellConsumeTeleport(w, from, to, kind, directional)
		})
		break
	}
	return tells
}

func (s *Server) dismountProtectedMob(ent *mobEntity, tells mobProtection) mobProtection {
	m, w := ent.mob, ent.w
	if vehicle := m.Vehicle; vehicle != nil && entity.DismountMob(w, vehicle, m) {
		news := mobSeatNews(ent, vehicle, rules.GameEventEntityDismount)
		tells = append(tells, func() { s.sendSeatNews([]seatNews{news}) })
	}
	if f := ent.fixtureSeat; f != nil {
		ent.clearFixtureSeat()
		tells = append(tells, func() { s.releaseMobFromFixture(ent, f, true) })
	}
	if ent.vehicle != nil || ent.cart != nil {
		ent.vehicle, ent.cart = nil, nil
		m.RidesVehicle, m.BoardingCooldown = false, boardingCooldown
		m.Carrier = uuid.Nil
		tells = append(tells, func() { s.leaveBoatOrCartSeat(ent) })
	}
	return tells
}

type wardenVibrationSend struct {
	w        *world.World
	id       int32
	particle *entity.WardenVibrationParticle
	eye      float64
}

func (fx *mobEffects) wardenVibrationQueue(send wardenVibrationSend) {
	const id = protocol.ParticleVibration
	var data protocol.Buffer
	data.PutVarInt(1)
	data.PutVarInt(send.id)
	data.PutF32(float32(send.eye))
	data.PutVarInt(int32(send.particle.ArrivalTicks))
	fx.sends = append(fx.sends, mobSend{w: send.w, id: protocol.IDPlayLevelParticles, data: particleDataPayload(
		id, data.Bytes(), false, send.particle.X, send.particle.Y, send.particle.Z, 0, 0, 0, 0, 1),
		near: true, x: send.particle.X, y: send.particle.Y, z: send.particle.Z, radius: particleRange})
}

type mobSeatRelease struct {
	ent          *mobEntity
	keepPosition bool
}

func (s *Server) releaseMobSeat(release mobSeatRelease) {
	s.removeMobFromBoat(release.ent, !release.keepPosition)
	s.removeMobFromMinecart(release.ent, !release.keepPosition)
}

func (fx *mobEffects) remove(w *world.World, id int32) {
	fx.removals[w] = append(fx.removals[w], id)
}

func (fx *mobEffects) release(ent *mobEntity) {
	if ent.vehicle != nil || ent.cart != nil {
		fx.releases = append(fx.releases, mobSeatRelease{ent: ent})
	}
}

// Hold mobsMu and remove the old body before transferring its seat to the replacement.
func (fx *mobEffects) convert(cv mobConversion) {
	cv.old.converting = true
	fx.remove(cv.w, cv.old.mob.ID)
	fx.scoreDrops = append(fx.scoreDrops, goneMob{cv.old.uuid, plugin.RemoveTransform})
	fx.converts = append(fx.converts, cv)
}

// Apply effects in packet order after releasing mobsMu.
func (fx *mobEffects) apply(s *Server, in *mobTickInputs) {
	s.finishMobCompasses(fx.lodestoneMobs)
	s.rollDeathLoot(fx.deaths)
	applyEach(s, fx.gameEvents, func(s *Server, event mobGameEvent) {
		s.gameEvent(event.w, event.event, event.x, event.y, event.z, event.context)
	})
	applyEach(s, fx.villagerSignals, (*Server).applyVillagerSignal)
	applyEach(s, fx.raiderDeaths, (*Server).finishRaiderDeath)
	applyEach(s, fx.releases, (*Server).releaseMobSeat)
	s.registerWake(fx.loaded)
	s.touchGateways(fx.gateways)
	applyEach(s, fx.travels, (*Server).finishMobTravel)
	s.settleDepartures(fx.departures, fx.written)
	applyEach(s, fx.births, (*Server).finishBreeding)
	applyEach(s, fx.vibrations, func(_ *Server, send wardenVibrationSend) {
		fx.wardenVibrationQueue(send)
	})
	s.sendMobSends(fx.sends)
	fx.protection.tell()
	s.finishHorseEvents(fx.horseEvents)
	s.tickMounts()
	applyEach(s, fx.inks, (*Server).sendMobInk)
	applyEach(s, fx.turtleEggs, (*Server).layTurtleEgg)
	applyEach(s, fx.stompedEggs, (*Server).removeStompedEgg)
	applyEach(s, fx.frogspawns, (*Server).layFrogspawn)
	applyEach(s, fx.eggs, (*Server).spawnEgg)
	applyEach(s, fx.leashDrops, (*Server).finishMobLeashDrop)
	applyEach(s, fx.petDeaths, (*Server).tellPetDeath)
	s.fireMobDeaths(fx)
	s.fireMobMoves(fx.moves)
	applyEach(s, fx.deaths, (*Server).scatterDrops)
	// The board's listener broadcasts, so this runs after the mob lock.
	for _, gone := range fx.scoreDrops {
		name := gone.id.String()
		s.scoreboard.EntityRemoved(name)
		s.dropEntityData(name)
		s.fireEntityRemove(gone.id, gone.cause)
	}
	applyEach(s, fx.xpDrops, (*Server).spawnMobXp)
	applyEach(s, fx.dragonDeaths, (*Server).applyDragonDeath)
	applyEach(s, fx.strikes, func(s *Server, strike mobStrike) { s.landingBlow(strike, in.inWorld[strike.w]) })
	s.applyLivePufferTouches(fx.pufferTouches, in.inWorld)
	applyEach(s, fx.contacts, func(s *Server, hurt mobContact) {
		if c := in.clientByEntityID[hurt.victimID]; c != nil && c.theWorld() == hurt.w {
			s.sulfurBurnPlayer(c, hurt)
		}
	})
	applyEach(s, fx.blazeShots, (*Server).blazeShoot)
	applyEach(s, fx.breezeShots, (*Server).breezeShoot)
	applyEach(s, fx.ghastShots, (*Server).ghastShoot)
	applyEach(s, fx.standRams, (*Server).ramStand)
	applyEach(s, fx.roars, (*Server).ravagerRoared)
	applyEach(s, fx.dragonSweeps, (*Server).dragonSwept)
	applyEach(s, fx.dragonShots, (*Server).dragonEffect)
	applyEach(s, fx.witherShots, (*Server).witherShoot)
	applyEach(s, fx.witherSpawns, (*Server).tellWitherSpawn)
	applyEach(s, fx.spits, (*Server).spitShoot)
	applyEach(s, fx.snowballs, (*Server).snowballShoot)
	applyEach(s, fx.creakingHurts, (*Server).creakingHurtHeart)
	for _, c := range fx.dolphinGrace {
		c.applyDolphinGrace()
	}
	for _, c := range fx.blinded {
		c.applyBlindness()
	}
	for _, c := range fx.axolotlSupport {
		c.applyAxolotlSupport()
	}
	applyEach(s, fx.curses, func(s *Server, curse elderCurse) { s.elderGuardianCurse(curse, in.inWorld[curse.w]) })
	applyEach(s, fx.darkness, (*Server).applyWardenDarkness)
	applyEach(s, fx.horns, (*Server).dropGoatHorn)
	applyEach(s, fx.throws, (*Server).throwPiglinItem)
	applyEach(s, fx.tradeDraws, (*Server).finishTradeDraw)
	applyEach(s, fx.resends, (*Server).resendMerchantOffers)
	applyEach(s, fx.tramples, (*Server).mobTrampled)
	applyEach(s, fx.grazes, (*Server).mobGrazedGround)
	applyEach(s, fx.raids, (*Server).mobRaidedCrop)
	applyEach(s, fx.berryPicks, (*Server).mobPickedBerries)
	applyEach(s, fx.snowMelts, (*Server).mobMeltedSnow)
	applyEach(s, fx.blockTakes, (*Server).mobMovedBlock)
	applyEach(s, fx.farming, (*Server).mobFarmed)
	applyEach(s, fx.breaks, func(s *Server, b mobBlockBreak) { s.mobBrokeBlock(b) })
	applyEach(s, fx.smashes, (*Server).witherSmashed)
	applyEach(s, fx.roses, (*Server).witherRoseLeft)
	applyEach(s, fx.acts, (*Server).mobActed)
	applyEach(s, fx.golems, (*Server).spawnVillageGolem)
	applyEach(s, fx.shoulders, (*Server).perch)
	applyEach(s, fx.doorOps, (*Server).mobDoorWork)
	applyEach(s, fx.bedOps, (*Server).mobBedWork)
	applyEach(s, fx.cauldrons, (*Server).mobDousedCauldron)
	var disks []mobDisk
	for _, l := range fx.located {
		disks = append(disks, s.mobLocated(l)...)
	}
	s.applyDisks(disks)
	applyEach(s, fx.sculkSteps, func(s *Server, st mobSculkStep) { s.mobSteppedOnSculk(st) })
	applyEach(s, fx.oreTouches, func(s *Server, g mobGraze) { s.lightRedstoneOre(g.w, g.x, g.y, g.z) })
	applyEach(s, fx.snowTrail, (*Server).mobLaidSnow)
	applyEach(s, fx.infests, (*Server).finishInfest)
	applyEach(s, fx.blasts, (*Server).runExplosion)
	applyEach(s, fx.creeperClouds, (*Server).spawnCreeperCloud)
	applyEach(s, fx.shots, (*Server).spawnMobShot)
	applyEach(s, fx.bullets, (*Server).spawnShulkerBullet)
	applyEach(s, fx.copies, (*Server).spawnShulkerCopy)
	applyEach(s, fx.shoves, (*Server).shoveBodiesBy)
	applyEach(s, fx.potions, (*Server).spawnMobPotion)
	s.showWitherBars(fx.witherBars)
	fx.tellRemovals(s)
	s.sendSeatNews(fx.mountNews)
	applyEach(s, s.fireSlimeSplits(fx.splits), (*Server).spawnSplitCube)
	applyEach(s, fx.converts, (*Server).finishConversion)
	applyEach(s, fx.hiveStays, (*Server).storeHiveBee)
	applyEach(s, fx.cropGrowth, (*Server).growBeeCrop)
	applyEach(s, fx.calls, (*Server).finishReinforcement)
	applyEach(s, fx.traps, (*Server).springSkeletonTrap)
	applyEach(s, fx.statues, (*Server).placeCopperStatue)
	applyEach(s, fx.chestLids, (*Server).applyChestLid)
	applyEach(s, fx.chestSyncs, (*Server).syncGolemChest)
	applyEach(s, fx.fangCasts, (*Server).spawnFangs)
	applyEach(s, fx.vexCalls, (*Server).summonVex)
	applyEach(s, fx.triggers, (*Server).fireMobEffectTrigger)
}

func applyEach[T any](s *Server, effects []T, apply func(*Server, T)) {
	for _, e := range effects {
		apply(s, e)
	}
}

func (fx *mobEffects) tellRemovals(s *Server) {
	for _, dim := range s.allDims() {
		if ids, ok := fx.removals[dim.w]; ok {
			s.broadcastWorld(dim.w, protocol.IDPlayRemoveEntities, removeEntitiesPayload(ids))
		}
	}
}

type petDeath struct {
	owner   uuid.UUID
	message protocol.Text
}

func (s *Server) tellPetDeath(d petDeath) {
	if c := s.clientByUUID(d.owner); c != nil {
		c.send(protocol.IDPlaySystemChat, systemChatPayload(d.message, false))
	}
}
