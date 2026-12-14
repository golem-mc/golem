package server

import (
	legacyrand "math/rand"
	"math/rand/v2"
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const mannequinEntityID = "minecraft:mannequin"

type mannequinEntity struct {
	mannequin *entity.Mannequin
	w         *world.World
	uuid      uuid.UUID
	bodySeat
	bodyTrack[struct{}]
	tags    nbt.StringSet
	custom  customName
	look    entityLook
	locator locatorBar
	portal  rules.EntityPortal

	sync  []mannequinSynched
	shown mannequinShown
}

var mannequinTracker = trackedKind[*mannequinEntity, struct{}]{
	twinAt:           (*Server).mannequinTwinAt,
	setDead:          func(ent *mannequinEntity) { ent.mannequin.Dead = true },
	portal:           func(it *mannequinEntity) *rules.EntityPortal { return &it.portal },
	gatewaySet:       func(_ *Server, it *mannequinEntity, to player.Position) { it.mannequin.SetPos(to.X, to.Y, to.Z) },
	invalidatePiston: func(dim *dimension) { dim.pistons.mannequins.built = false },
	pistonBit:        pistonMannequins,
	admitsType:       func(typ string) bool { return typ == mannequinEntityID },
	steppedPath:      true,
	frozenSchedule:   true,
	rangeChunks:      registry.EntityTypeMannequin.Size().TrackingRange,
	interval:         registry.EntityTypeMannequin.Size().UpdateInterval,
	lock:             func(s *Server) *sync.Mutex { return &s.mannequinsMu },
	list:             func(s *Server) *[]*mannequinEntity { return &s.mannequins },
	chunks:           func(s *Server) *entity.ChunkIndex[*mannequinEntity] { return &s.mannequinChunks },
	filing:           func(it *mannequinEntity) *entity.Filing { return &it.mannequin.Filing },
	uuid:             func(it *mannequinEntity) uuid.UUID { return it.uuid },
	track:            func(ent *mannequinEntity) *bodyTrack[struct{}] { return &ent.bodyTrack },
	world:            func(ent *mannequinEntity) *world.World { return ent.w },
	id:               func(ent *mannequinEntity) int32 { return ent.mannequin.ID },
	dead:             func(ent *mannequinEntity) bool { return ent.mannequin.Dead },
	box:              func(ent *mannequinEntity) [6]float64 { return corners(ent.mannequin.BlastBox()) },
	pose: func(ent *mannequinEntity) bodyPose {
		m := ent.mannequin
		return bodyPose{x: m.X, y: m.Y, z: m.Z, yaw: m.Yaw, pitch: m.Pitch, onGround: m.OnGround}
	},
	pairing: mannequinPairing,

	portalDimensions: func(*mannequinEntity) (float64, float64) { return 0.6, 1.8 },
	seat:             (*mannequinEntity).riderSeat,
	delta:            mannequinDelta,
	dirtyAttributes:  mannequinDirtyAttributes,
	motion: func(ent *mannequinEntity) (float64, float64, float64) {
		return ent.mannequin.VX, ent.mannequin.VY, ent.mannequin.VZ
	},
}

func mannequinDelta(ent *mannequinEntity) []byte {
	metadata := mannequinTickMetadata(ent)
	if metadata != nil {
		ent.needsSync = true
	}
	return metadata
}

func mannequinDirtyAttributes(ent *mannequinEntity) []byte {
	if attrs := ent.mannequin.Attributes.TakeDirty(); len(attrs) > 0 {
		return attributesPayload(ent.mannequin.ID, attrs)
	}
	return nil
}

func mannequinPairing(ent *mannequinEntity) []outbound {
	m := ent.mannequin
	refreshMannequinSynched(ent)
	spawn := spawnEntityPayload(spawnEntity{
		id: m.ID, uuid: ent.uuid, typ: protocol.EntityTypeMannequin,
		x: m.X, y: m.Y, z: m.Z, vx: ent.sentVX, vy: ent.sentVY, vz: ent.sentVZ,
		pitch: encodeAngle(m.Pitch), yaw: encodeAngle(m.Yaw), headYaw: encodeAngle(m.Yaw),
	})
	packets := spawnAndMetadata(spawn, mannequinMetadataPayload(ent, false))
	packets = append(packets, outbound{id: protocol.IDPlayUpdateAttributes, data: attributesPayload(m.ID, m.Attributes.Syncable())})
	var used [8]int
	n := 0
	slots := mannequinEquipmentNow(m)
	for slot, stack := range slots {
		if !stack.Empty() {
			used[n] = slot
			n++
		}
	}
	if n > 0 {
		packets = append(packets, outbound{id: protocol.IDPlayEntityEquipment, data: equipmentEntriesPayload(m.ID, slots[:], used[:n])})
	}
	return ent.seatPairing(packets)
}

func (s *Server) registerMannequin(ent *mannequinEntity) {
	ent.mannequin.Combust = func(ticks int, src entity.CombustSource) int {
		return s.askMannequinCombust(ent, ticks, src)
	}
	ent.sentVX, ent.sentVY, ent.sentVZ = ent.mannequin.VX, ent.mannequin.VY, ent.mannequin.VZ
	mannequinTickMetadata(ent) // seeds the baseline the tracking pass compares against
	mannequinTracker.register(s, ent)
}

func (s *Server) tickMannequins() {
	s.lockTick(&s.mannequinsMu)
	none := len(s.mannequins) == 0
	s.unlockTick(&s.mannequinsMu)
	if none {
		return
	}
	teams := s.pushTeams()
	gate := s.newEntityGate()
	pushes := s.mannequinPushInputs(teams, gate)
	var held []*mannequinEntity
	mannequinTracker.passUnless(s, s.trackingWatchers(), true, func(ent *mannequinEntity) bool {
		if ent.riding() || gate.ticksLoaded(ent.w, ent.mannequin.X, ent.mannequin.Z) {
			return false
		}
		held = append(held, ent)
		return true
	})
	defer func() { mannequinTracker.dormantPass(s, held) }()
	var effects []mannequinTickEffect
	var located []mannequinLocated
	var travels []portalTravel[*mannequinEntity]
	var gates []gatewayTouch
	var bubbles []bubbleSurface
	var tramples []mobTrample
	var steps []groundStep
	var snows []cellSpot
	s.lockTick(&s.mannequinsMu)
	alive := s.mannequins[:0]
	stepping := s.mannequinStepScratch[:0]
	for _, ent := range s.mannequins {
		if ent.mannequin.Dead || ent.riding() {
			alive = append(alive, ent)
			stepping = append(stepping, ent)
			continue
		}
		m := ent.mannequin
		if !gate.ticksLoaded(ent.w, m.X, m.Z) {
			alive = append(alive, ent)
			continue
		}
		if mannequinTracker.portalStep(s, gate, ent, portalCooldownTicks, &gates, &travels) {
			continue
		}
		alive = append(alive, ent)
		stepping = append(stepping, ent)
	}
	s.mannequins = alive
	for _, ent := range stepping {
		m := ent.mannequin
		from := player.Position{X: m.X, Y: m.Y, Z: m.Z}
		riding := ent.riding()
		var step entity.MannequinStep
		wasOnGround := m.OnGround
		vx, vy, vz := m.VX, m.VY, m.VZ
		if riding {
			vx, vy, vz = 0, 0, 0
			step = m.RideStep(ent.w)
		} else {
			step = m.Step(ent.w)
		}
		if step.Located != 0 {
			located = append(located, mannequinLocated{ent: ent, x: from.X, y: from.Y, z: from.Z, vx: vx, vy: vy, vz: vz, changed: step.Located, onGround: wasOnGround})
		}
		if step.Landing {
			located = append(located, mannequinLocated{ent: ent, x: m.X, y: m.Y, z: m.Z, vx: m.VX, vy: m.VY, vz: m.VZ, changed: entity.LocatedMoved | entity.LocatedLanded, onGround: m.OnGround})
		}
		var hurts []mannequinHurt
		drowned, extinguished, slid := m.EnvironmentStep(ent.w, from, func(amount float64, typ registry.DamageType) {
			if fx, landed := s.hurtMannequinLocked(ent, amount, typ, 0, 0, nil, false, nil); landed {
				hurts = append(hurts, fx)
			}
		}, func(x, y, z int32) {
			bubbles = append(bubbles, bubbleSurface{ent.w, x, y, z})
		}, func(x, y, z int32) {
			snows = append(snows, cellSpot{ent.w, x, y, z})
		})
		if !riding {
			tr := mobTrample{w: ent.w, x: m.X, y: m.Y, z: m.Z, width: entity.MannequinWidth, height: entity.MannequinHeight,
				fall: step.Landed, plain: true, uuid: ent.uuid}
			if step.Landed > 0 {
				tramples = append(tramples, tr)
			} else if m.OnGround {
				if world.IsTurtleEgg(ent.w.BlockAt(rules.BlockOf(m.X), rules.BlockOf(m.Y-0.2), rules.BlockOf(m.Z))) {
					tramples = append(tramples, tr)
				}
			}
			if m.OnGround {
				if st, ok := groundStepOf(ent.w, m.X, m.Y, m.Z, entity.MannequinWidth/2, true); ok {
					steps = append(steps, st)
				}
			}
		}
		if len(hurts) > 0 || drowned || extinguished || slid {
			effects = append(effects, mannequinTickEffect{ent: ent, hurts: hurts, drowned: drowned, extinguished: extinguished, slid: slid, silent: ent.look.silent, pos: player.Position{X: ent.mannequin.X, Y: ent.mannequin.Y, Z: ent.mannequin.Z}})
		}
		if !riding {
			pushes.worlds[ent.w].push(ent, teams)
		}
		if ent.look.silent {
			step.Powder = false
		}
		if step.Remove || step.Damage > 0 || step.Powder || step.Particles > 0 {
			effects = append(effects, mannequinTickEffect{ent: ent, step: step, pos: player.Position{X: ent.mannequin.X, Y: ent.mannequin.Y, Z: ent.mannequin.Z}})
		}
	}
	clear(stepping)
	s.mannequinStepScratch = stepping[:0]
	s.unlockTick(&s.mannequinsMu)
	for _, tr := range travels {
		ent := tr.it
		mannequinTracker.crossPortal(s, ent, tr.kind, s.registerMannequin, func(to *world.World, at player.Position) (*mannequinEntity, bool) {
			at.Pitch = ent.mannequin.Pitch
			twin := s.mannequinTwinAt(ent, s.dimensionOfWorld(to), command.Move{Pos: at})
			return twin, twin != nil
		}, nil)
	}
	s.touchGateways(gates)
	s.applyMannequinPushes(pushes)
	applyEach(s, bubbles, (*Server).sendBubbleSurface)
	s.runGroundSteps(steps)
	applyEach(s, tramples, (*Server).mobTrampled)
	applyEach(s, snows, (*Server).meltCellSnow)
	var disks []mobDisk
	for _, l := range located {
		disks = append(disks, s.mannequinLocated(l)...)
	}
	s.applyDisks(disks)
	for _, fx := range effects {
		if fx.slid {
			s.slideMannequinHoney(fx.ent, honeySlide{fx.ent.w, fx.ent.mannequin.ID, fx.pos.X, fx.pos.Y, fx.pos.Z}, fx.silent)
		}
		if fx.drowned {
			s.broadcastWorld(fx.ent.w, protocol.IDPlayEntityEvent, entityEventPayload(fx.ent.mannequin.ID, protocol.EntityEventDrown))
		}
		if fx.extinguished {
			p := fx.pos
			s.broadcastSoundID(fx.ent.w, registry.SoundEntityGenericExtinguishFire, protocol.SoundCategoryNeutral, p.X, p.Y, p.Z, 0.7, 1.6+(rand.Float32()-rand.Float32())*0.4)
		}
		for _, hurt := range fx.hurts {
			s.tellMannequinHurt(hurt)
		}
		if fx.step.Particles > 0 {
			s.sendBlockParticles(fx.ent.w, protocol.ParticleBlock, fx.step.ParticleState, fx.step.ParticleX, fx.pos.Y, fx.step.ParticleZ, 0, 0, 0, 0.15, fx.step.Particles)
		}
		if fx.step.Remove {
			s.broadcastWorld(fx.ent.w, protocol.IDPlayEntityEvent,
				entityEventPayload(fx.ent.mannequin.ID, protocol.EntityStatusDeathPoof))
			s.killMannequin(fx.ent)
		} else if fx.step.Powder {
			p := fx.pos
			s.broadcastSoundID(fx.ent.w, fx.step.PowderSound, protocol.SoundCategoryNeutral, p.X, p.Y, p.Z, 1, 1)
		} else if fx.step.Damage > 0 {
			if fx.step.DamageType == rules.DamageTypeFall {
				p := fx.pos
				s.broadcastSoundID(fx.ent.w, rules.FallSound(fx.step.Damage, rules.FallGeneric), protocol.SoundCategoryNeutral, p.X, p.Y, p.Z, 1, 1)
				if sound, volume, pitch, ok := blockFallSound(fx.ent.w, p.X, p.Y, p.Z); ok {
					s.broadcastSoundID(fx.ent.w, sound, protocol.SoundCategoryNeutral, p.X, p.Y, p.Z, volume, pitch)
				}
			}
			s.hurtMannequin(fx.ent, fx.step.Damage, fx.step.DamageType, 0, 0, nil, false)
		}
	}
}

type mannequinTickEffect struct {
	drowned, extinguished bool
	slid, silent          bool
	hurts                 []mannequinHurt
	ent                   *mannequinEntity
	step                  entity.MannequinStep
	pos                   player.Position
}

func (s *Server) mannequinsWhere(w *world.World, keep func(*entity.Mannequin) bool) (hit []*mannequinEntity) {
	eachLive(s, &mannequinTracker, w, func(ent *mannequinEntity) {
		if !ent.mannequin.Dying() && keep(ent.mannequin) {
			hit = append(hit, ent)
		}
	})
	return hit
}

func (s *Server) hurtMannequin(ent *mannequinEntity, amount float64, damageType registry.DamageType, causeID, directID int32, at *[3]float64, creative bool) (landed bool) {
	return s.hurtMannequinBy(ent, amount, damageType, causeID, directID, at, creative, nil)
}

type mannequinKnockback struct {
	x, z, yaw, extra float64
}

func (s *Server) hurtMannequinBy(ent *mannequinEntity, amount float64, damageType registry.DamageType, causeID, directID int32, at *[3]float64, creative bool, shove *mannequinKnockback) bool {
	_, landed := s.hurtMannequinFx(ent, amount, damageType, causeID, directID, at, creative, shove)
	return landed
}

func (s *Server) hurtMannequinFx(ent *mannequinEntity, amount float64, damageType registry.DamageType, causeID, directID int32, at *[3]float64, creative bool, shove *mannequinKnockback) (mannequinHurt, bool) {
	s.mannequinsMu.Lock()
	fx, landed := s.hurtMannequinLocked(ent, amount, damageType, causeID, directID, at, creative, shove)
	s.mannequinsMu.Unlock()
	if landed {
		s.tellMannequinHurt(fx)
	}
	return fx, landed
}

func (s *Server) mannequinVictim(ent *mannequinEntity, fx mannequinHurt, attacker, direct func() rules.LootEntity, indirect bool) advancement.Entity {
	return advancement.Entity{Loot: func() rules.LootEntity {
		return rules.LootEntity{Type: mannequinEntityID, ScoreHolder: ent.uuid.String()}
	}, Blow: &advancement.Blow{Dealt: fx.dealt, Taken: fx.taken, Type: fx.typ, Attacker: attacker, Direct: direct, Indirect: indirect}}
}

type mannequinHurt struct {
	ent               *mannequinEntity
	w                 *world.World
	id, cause, direct int32
	typ               registry.DamageType
	at                *[3]float64
	x, y, z           float64
	softened, died    bool
	protection        *mannequinProtection

	dealt, taken float64
}

type mannequinProtection struct {
	ent       *mannequinEntity
	watchers  []uuid.UUID
	equipment []byte
	actions   []registry.ConsumeEffect
}

func (s *Server) hurtMannequinLocked(ent *mannequinEntity, amount float64, damageType registry.DamageType, causeID, directID int32, at *[3]float64, creative bool, shove *mannequinKnockback) (mannequinHurt, bool) {
	m := ent.mannequin
	if m.InvulnerableTo(damageType, creative) {
		return mannequinHurt{}, false
	}
	hurt := m.HurtBy(amount, damageType, damageType.InTag(registry.DamageTypeTagIDBypassesCooldown))
	if !hurt.Landed {
		return mannequinHurt{}, false
	}
	if !hurt.Softened && shove != nil && !damageType.InTag(registry.DamageTypeTagIDNoKnockback) {
		scale := rules.KnockbackScale(m.Attributes)
		m.KnockbackFrom(shove.x, shove.z, 0.4, scale)
		m.KnockbackAlong(shove.yaw, shove.extra, scale)
	}
	fx := mannequinHurt{ent: ent, w: ent.w, id: m.ID, cause: causeID, direct: directID, typ: damageType, at: at, x: m.X, y: m.Y, z: m.Z,
		softened: hurt.Softened, died: hurt.Died, dealt: amount, taken: hurt.Taken}
	if saved := hurt.Protection; saved != nil {
		syncMannequinEffects(ent)
		watchers := trackedWatchers(ent.tracked)
		var equipment []byte
		if len(watchers) != 0 {
			slots := mannequinEquipmentNow(m)
			equipment = equipmentEntriesPayload(m.ID, slots[:], []int{saved.Slot})
		}
		fx.protection = &mannequinProtection{ent: ent, watchers: watchers, equipment: equipment, actions: saved.WorldActions}
	}
	return fx, true
}

func (s *Server) tellMannequinHurt(fx mannequinHurt) {
	if fx.taken > 0 {
		s.gameEvent(fx.w, rules.GameEventEntityDamage, fx.x, fx.y, fx.z, s.attackerEventContext(fx.cause))
	}
	if fx.died {
		s.nonLivingDied(fx.w, fx.x, fx.y, fx.z, rules.GameEventContext{})
	}
	if !fx.softened {
		s.broadcastWorld(fx.w, protocol.IDPlayDamageEvent, damageEventPayloadAt(fx.id, fx.typ, fx.cause, fx.direct, fx.at))
		sound := registry.SoundEntityGenericHurt
		if fx.died {
			sound = registry.SoundEntityGenericDeath
		}
		if fx.protection == nil {
			s.broadcastSoundID(fx.w, sound, protocol.SoundCategoryNeutral, fx.x, fx.y, fx.z, 1, (rand.Float32()-rand.Float32())*0.2+1)
		}
	}
	if p := fx.protection; p != nil {
		pos := player.Position{X: fx.x, Y: fx.y, Z: fx.z}
		applyConsumeWorldEffects(p.actions, func(diameter float32, directional bool) {
			pos = s.teleportProtectedMannequin(fx.w, p, pos, diameter, directional)
		}, func(sound protocol.SoundHolder) {
			s.playConsumeSound(fx.w, sound, protocol.SoundCategoryNeutral, pos.X, pos.Y, pos.Z)
		})
		if len(p.watchers) != 0 {
			s.tellWatchers(fx.w, p.watchers, []outbound{
				{id: protocol.IDPlayEntityEvent, data: entityEventPayload(fx.id, protocol.EntityStatusTotem)},
				{id: protocol.IDPlayEntityEquipment, data: p.equipment},
			})
		}
	}
	if fx.died {
		s.broadcastWorld(fx.w, protocol.IDPlayEntityEvent, entityEventPayload(fx.id, protocol.EntityStatusDeath))
	}
	s.mannequinInfestedHurt(fx.ent)
}

func (s *Server) teleportProtectedMannequin(w *world.World, p *mannequinProtection, from player.Position, diameter float32, directional bool) player.Position {
	x, y, z, ok := rules.RandomTeleport(w, from.X, from.Y, from.Z, diameter, legacyrand.New(legacyrand.NewSource(rand.Int64())))
	if !ok {
		return from
	}
	ent := p.ent
	s.mannequinsMu.Lock()
	m := ent.mannequin
	if ent.w != w || m.Dead || m.Dying() || m.X != from.X || m.Y != from.Y || m.Z != from.Z {
		s.mannequinsMu.Unlock()
		return from
	}
	m.SetPos(x, y, z)
	m.FallDistance, m.ImpulseContextResetGraceTime = 0, 0
	mannequinTracker.markTeleportedLocked(s, ent)
	s.mannequinsMu.Unlock()

	s.tellWatchers(w, p.watchers, []outbound{
		{id: protocol.IDPlayEntityEvent, data: entityEventPayload(m.ID, protocol.EntityStatusTeleportParticles)},
	})
	s.gameEvent(w, rules.GameEventTeleport, from.X, from.Y, from.Z, rules.GameEventContext{Mob: ent.uuid})
	to := player.Position{X: x, Y: y, Z: z}
	s.tellConsumeTeleport(w, from, to, registry.EntityTypeMannequin, directional)
	return to
}

func (c *client) attackMannequin(target int32) bool {
	s := c.srv
	s.mannequinsMu.Lock()
	ent := mannequinTracker.byIDLocked(s, c.theWorld(), target)
	if ent == nil {
		s.mannequinsMu.Unlock()
		return false
	}
	minX, minY, minZ, maxX, maxY, maxZ := ent.mannequin.BlastBox()
	snap := s.snapshotOf(&mannequinEntityOps, ent, nil)
	victim := smashVictim{id: ent.mannequin.ID, x: ent.mannequin.X, y: ent.mannequin.Y, z: ent.mannequin.Z,
		onGround: ent.mannequin.OnGround, halfWidth: (maxX - minX) / 2}
	s.mannequinsMu.Unlock()
	if !c.withinAttackRange(minX, minY, minZ, maxX, maxY, maxZ) {
		return true
	}
	held := c.attackWeapon()
	blow, ok := c.prepareAttack(held, protocol.EntityTypeMannequin, true, snapshotLoot(snap))
	if !ok {
		return true
	}
	pos := c.player.Position()
	extra := rules.AttackKnockback(rules.EnchantedKnockback(held, &blow.context, c.attackKnockbackBase()), blow.feedback.Knockback)
	fx, landed := s.hurtMannequinFx(ent, blow.damage, blow.context.DamageType, c.player.EntityID+1, c.player.EntityID+1, nil,
		c.player.GameMode() == protocol.GameModeCreative, &mannequinKnockback{x: pos.X, z: pos.Z, yaw: float64(pos.Yaw), extra: extra})
	if !landed {
		c.attackSound(soundAttackNoDamage)
		return true
	}
	c.hurtEntityAdvancements(s.mannequinVictim(ent, fx, c.LootEntity, c.LootEntity, false))
	c.endSprintAfterKnockback(extra)
	w := c.theWorld()
	if blow.feedback.Sweep {
		c.sweepHurt(w, held, blow.baseDamage, target, minX, minY, minZ, maxX, maxY, maxZ, blow.strength)
	}
	c.landedBlowFeedback(blow.feedback, target)
	if blow.smash {
		victim.damage = blow.damage
		c.landSmash(w, blow.fall, victim)
	}
	c.finishMeleeItemEffects(held, blow.context, blow.fall, blow.smash)
	c.awardWeaponHit(held)
	c.wearAttackWeapon(registry.StackDamagePerAttack(held))
	c.exhaust(rules.AttackExhaustion)
	return true
}

func (s *Server) killMannequin(ent *mannequinEntity) {
	s.stopSeatRiding(ent)
	s.mannequinsMu.Lock()
	ent.mannequin.Dead = true
	mannequinTracker.unfile(ent)
	s.mannequins = slices.DeleteFunc(s.mannequins, func(o *mannequinEntity) bool { return o == ent })
	s.mannequinsMu.Unlock()
	s.entityDestroyed(ent.uuid)
	s.broadcastWorld(ent.w, protocol.IDPlayRemoveEntities,
		removeEntitiesPayload([]int32{ent.mannequin.ID}))
	m := ent.mannequin
	s.fireBodyEffects(ent.w, m.AllEffects(), m.ID, m.X, m.Y, m.Z, m.BlastBox)
}

func (s *Server) mannequinInfestedHurt(ent *mannequinEntity) {
	m := ent.mannequin
	if !m.HasEffect(effectInfested) {
		return
	}
	r := s.infestRng
	if r.Float32() > rules.InfestedChance {
		return
	}
	_, height := m.Dimensions()
	lx, ly, lz := entity.LookVector(m.Yaw, m.Pitch)
	for range rules.InfestedCount(r) {
		vx, vy, vz := rules.InfestedLaunch(r, lx, ly, lz)
		s.finishInfest(mobInfest{w: ent.w, release: true,
			px: m.X, py: m.Y + height/2, pz: m.Z, vx: vx, vy: vy, vz: vz})
	}
}

func mannequinView(s *Server, ent *mannequinEntity, v *snapView) {
	m := ent.mannequin
	*v = snapView{dead: m.Dead || m.Dying(), id: m.ID, w: ent.w, mu: &s.mannequinsMu, tags: &ent.tags, uuid: ent.uuid, typ: mannequinEntityID, pos: player.Position{X: m.X, Y: m.Y, Z: m.Z, Yaw: m.Yaw, Pitch: m.Pitch}, box: mannequinTracker.box(ent), eye: m.EyeHeight(), hasEye: true}
}

func mannequinNames(s *Server, ent *mannequinEntity, v *snapView) {
	v.plain = "Mannequin"
	v.custom = ent.custom.tag()
}

func (ent *mannequinEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	s := e.srv
	s.mannequinsMu.Lock()
	m := ent.mannequin
	x, y, z, yaw, pitch := m.X, m.Y, m.Z, m.Yaw, m.Pitch
	before := mannequinEquipmentNow(m)
	applyMannequinTag(ent, data)
	if x != m.X || y != m.Y || z != m.Z || yaw != m.Yaw || pitch != m.Pitch {
		ent.teleported = true
	}
	payload := mannequinMetadataPayload(ent, true)
	now := mannequinEquipmentNow(m)
	used := equipmentChanged(before[:], now[:])
	packets := []outbound{{id: protocol.IDPlayEntityMetadata, data: payload}}
	if len(used) > 0 {
		packets = append(packets, outbound{id: protocol.IDPlayEntityEquipment, data: equipmentEntriesPayload(m.ID, now[:], used)})
	}
	if encodeAngle(yaw) != encodeAngle(m.Yaw) {
		packets = append(packets, outbound{id: protocol.IDPlayHeadRotation, data: mannequinHeadPayload(m.ID, m.Yaw)})
	}
	watchers := trackedWatchers(ent.tracked)
	w := ent.w
	s.mannequinsMu.Unlock()
	s.tellWatchers(w, watchers, packets)
}

func (s *Server) mannequinTwinAt(ent *mannequinEntity, to *dimension, move command.Move) *mannequinEntity {
	twin := mannequinOfTag(s, to.w, mannequinTag(ent).Entries())
	if twin == nil {
		return nil
	}
	twin.portal = ent.portal
	pos := move.Pos
	m := twin.mannequin
	m.SetPos(pos.X, pos.Y, pos.Z)
	m.Yaw = pos.Yaw
	m.Pitch = pos.Pitch
	if move.Command {
		m.VX, _, m.VZ = move.Carry(ent.mannequin.VX, 0, ent.mannequin.VZ)
	}
	return twin
}

func (s *Server) teleportMannequin(ent *mannequinEntity, move command.Move, by string) {
	to := move.Pos
	var watchers []uuid.UUID
	var turned bool
	var id int32
	mannequinTracker.teleport(s, ent, func() {
		m := ent.mannequin
		turned = encodeAngle(m.Yaw) != encodeAngle(to.Yaw)
		m.SetPos(to.X, to.Y, to.Z)
		m.Yaw = to.Yaw
		m.Pitch = to.Pitch
		m.VX, _, m.VZ = move.Carry(m.VX, 0, m.VZ)
		if !move.DeltaY || move.Command {
			m.VY = 0
		}
		if move.Command {
			m.OnGround = true
		}
		id = m.ID
		watchers = trackedWatchers(ent.tracked)
	})
	if turned {
		s.tellWatchers(ent.w, watchers, []outbound{{id: protocol.IDPlayHeadRotation, data: mannequinHeadPayload(id, to.Yaw)}})
	}
	logTeleported("mannequin", to, by)
}

func mannequinHeadPayload(id int32, yaw float32) []byte {
	var b protocol.Buffer
	b.PutVarInt(id)
	b.PutU8(encodeAngle(yaw))
	return b.Bytes()
}

func mannequinEquipmentNow(m *entity.Mannequin) [protocol.EquipSaddle + 1]protocol.ItemStack {
	return [protocol.EquipSaddle + 1]protocol.ItemStack{m.MainHand, m.OffHand, m.Worn[0], m.Worn[1], m.Worn[2], m.Worn[3], protocol.EquipBody: m.Body, protocol.EquipSaddle: m.Saddle}
}

func (c *client) nameMannequin(target int32, held protocol.ItemStack) bool {
	s := c.srv
	s.mannequinsMu.Lock()
	ent := mannequinTracker.byIDLocked(s, c.theWorld(), target)
	if ent == nil {
		s.mannequinsMu.Unlock()
		return false
	}
	minX, minY, minZ, maxX, maxY, maxZ := ent.mannequin.BlastBox()
	pos := c.player.Position()
	if !rules.WithinEntityInteractionRange(c.entityRange(), pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z,
		minX, minY, minZ, maxX, maxY, maxZ) {
		s.mannequinsMu.Unlock()
		return false
	}
	visible := ent.custom.visible
	ent.custom = customNameOfStack(held)
	ent.custom.visible = visible
	payload := mannequinFieldsPayload(ent, true, func(_ int, f mannequinField) bool {
		return f.index == protocol.MetadataIndexCustomName
	})
	s.mannequinsMu.Unlock()
	s.broadcastWorld(c.theWorld(), protocol.IDPlayEntityMetadata, payload)
	return true
}
