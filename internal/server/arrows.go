package server

import (
	"log/slog"
	"sync"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// Lock order: player list, arrows, mobs.

type arrowEntity struct {
	arrow *entity.Arrow
	w     *world.World
	uuid  uuid.UUID

	bodyTrack[arrowMetadataState]
	shotMark

	entityType int32

	ownerUUID uuid.UUID

	piercingHit bool

	// The arrow lock guards the damage context as one snapshot.
	pierced []string

	portal rules.EntityPortal

	tags nbt.StringSet

	custom customName
	look   entityLook

	spawning bool
}

var arrowTracker = trackedKind[*arrowEntity, arrowMetadataState]{
	trackWorldChunks: true,

	admitsType: func(typ string) bool {
		return typ == arrowEntityID || typ == spectralArrowEntityID || typ == tridentEntityID
	},
	invalidatePiston: func(dim *dimension) { dim.pistons.arrows.built = false },
	pistonBit:        pistonArrows,

	rangeChunks:    registry.EntityTypeArrow.Size().TrackingRange,
	interval:       registry.EntityTypeArrow.Size().UpdateInterval,
	alwaysPosition: true,
	lock:           func(s *Server) *sync.Mutex { return &s.arrowsMu },
	list:           func(s *Server) *[]*arrowEntity { return &s.arrows },
	chunks:         func(s *Server) *entity.ChunkIndex[*arrowEntity] { return &s.arrowChunks },
	filing:         func(it *arrowEntity) *entity.Filing { return &it.arrow.Filing },
	uuid:           func(it *arrowEntity) uuid.UUID { return it.uuid },
	track:          func(it *arrowEntity) *bodyTrack[arrowMetadataState] { return &it.bodyTrack },
	world:          func(it *arrowEntity) *world.World { return it.w },
	id:             func(it *arrowEntity) int32 { return it.arrow.ID },
	dead:           func(it *arrowEntity) bool { return it.arrow.Dead },
	crossed: func(s *Server, it *arrowEntity, at player.Position) {
		it.arrow.VX, it.arrow.VY, it.arrow.VZ = 0, 0, 0
		it.arrow.Yaw, it.arrow.Pitch = at.Yaw, at.Pitch
		it.arrow.OwnerID = s.resolveOwner(it.ownerUUID)
	},
	pose: func(it *arrowEntity) bodyPose {
		a := it.arrow
		return bodyPose{x: a.X, y: a.Y, z: a.Z, yaw: a.Yaw, pitch: a.Pitch}
	},
	pairing: arrowPairing,
	own:     func(it *arrowEntity) arrowMetadataState { return arrowMetadataStateOf(it) },
}

type arrowMetadataState struct {
	crit     bool
	inGround bool
	flags    uint8
	noclip   bool
	color    int32
	pierce   int32

	noGravity bool
	silent    bool
	frozen    int32
	foil      bool
	loyalty   int32
	name      customName
}

func arrowMetadataStateOf(it *arrowEntity) arrowMetadataState {
	a := it.arrow
	return arrowMetadataState{
		crit: a.Crit, inGround: a.InGround, flags: it.look.flags(a.FireTicks > 0),
		noclip: a.NoPhysics,
		color:  arrowColor(a.Effect),
		pierce: a.PierceLevel,
		silent: it.look.silent, noGravity: a.NoGravity, frozen: int32(a.TicksFrozen), loyalty: a.Loyalty, foil: a.Foil,
		name: it.custom,
	}
}

const potionBaseColor = -13083194

func arrowColor(e entity.ArrowEffect) int32 {
	if e.HasColor {
		return e.Color
	}
	if e.Name == "" {
		if e.Tipped {
			return potionBaseColor
		}
		return -1
	}
	id, ok := registry.MobEffectID(e.Name)
	if !ok {
		return -1
	}
	return int32(uint32(0xFF000000) | uint32(registry.MobEffectOf(id).Color))
}

func pickupEffect(stack protocol.ItemStack) entity.ArrowEffect {
	contents, ok := stack.PotionContentsOf()
	if !ok {
		return entity.ArrowEffect{}
	}
	scale := float32(1)
	if rawScale, ok := stack.PotionDurationScale(); ok {
		scale = rawScale
	} else if registry.Item(stack.ItemID) == registry.ItemTippedArrow && !stack.Removes(protocol.DataComponentPotionDurationScale) {
		scale = tippedArrowScale
	}
	out := entity.ArrowEffect{
		Tipped: contents.Potion != protocol.NoPotion || len(contents.CustomEffects) > 0 ||
			contents.CustomColor != nil || contents.CustomName != nil,
	}
	if contents.CustomColor != nil {
		out.HasColor, out.Color = true, *contents.CustomColor
	}
	add := func(name string, ticks, amplifier int32) {
		if out.Name == "" {
			out.Name, out.Ticks, out.Amplifier = name, ticks, amplifier
			return
		}
		out.More = append(out.More, entity.ArrowStatus{Name: name, Ticks: ticks, Amplifier: amplifier})
	}
	if contents.Potion != protocol.NoPotion {
		for _, e := range registry.PotionEffects(contents.Potion) {
			add(e.Effect, scaledArrowTicks(e.Duration, scale), e.Amplifier)
		}
	}
	for _, e := range contents.CustomEffects {
		add(registry.MobEffectName(e.ID), scaledArrowTicks(e.Duration, scale), e.Amplifier)
	}
	return out
}

const tippedArrowScale = 0.125

func scaledArrowTicks(duration int32, scale float32) int32 {
	if duration == 0 || duration == -1 {
		return duration
	}
	if scaled := int32(float32(duration) * scale); scaled > 1 {
		return scaled
	}
	return 1
}

const spectralArrowGlowTicks = 200

func arrowPostEffects(it *arrowEntity) []effect.Instance {
	var out []effect.Instance
	if e := it.arrow.Effect; e.Name != "" {
		out = append(out, blowEffect(registry.MustMobEffect(e.Name), e.Ticks, e.Amplifier))
		for _, m := range e.More {
			out = append(out, blowEffect(registry.MustMobEffect(m.Name), m.Ticks, m.Amplifier))
		}
	}
	if it.entityType == protocol.EntityTypeSpectralArrow {
		out = append(out, blowEffect(registry.MobEffectGlowing, it.arrow.GlowTicks, 0))
	}
	return out
}

func arrowHitSound(w *world.World, a *entity.Arrow, sound registry.Sound) pendingSound {
	// Keep the explicit rounding to prevent a fused multiply-add.
	return pendingSound{w: w, sound: sound.Holder(), category: protocol.SoundCategoryNeutral,
		x: a.X, y: a.Y, z: a.Z, volume: 1.0, pitch: 1.2 / (float32(a.Rand.Float32()*0.2) + 0.9)}
}

func (s *Server) tickArrowPickups() {
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()

	type watcher struct {
		c        *client
		pos      player.Position
		dims     rules.PlayerDimensions
		creative bool
	}
	watchers := make(map[*world.World][]watcher)
	for _, c := range clients {
		if c.player == nil {
			continue
		}
		watchers[c.theWorld()] = append(watchers[c.theWorld()], watcher{
			c:        c,
			pos:      c.player.Position(),
			dims:     c.dims(c.player.Appearance().Pose),
			creative: c.player.GameMode() == protocol.GameModeCreative,
		})
	}

	var pickups []arrowPickup
	s.lockTick(&s.arrowsMu)
	for _, it := range s.arrows {
		if it.arrow.Dead {
			continue
		}
		for _, w := range watchers[it.w] {
			if w.c.theWorld() != it.w {
				continue // crossed to another dimension since the snapshot
			}
			if it.arrow.CanPickUp(w.creative) && arrowWithinTouch(w.pos, w.dims, it.arrow) {
				pickups = append(pickups, arrowPickup{arrow: it, collector: w.c})
				break
			}
		}
	}
	s.unlockTick(&s.arrowsMu)
	for _, p := range pickups {
		s.arrowPickup(p)
	}
}

type arrowPickup struct {
	arrow     *arrowEntity
	collector *client
}

type arrowPlayerHit struct {
	hitSound    registry.Sound
	arrow       *arrowEntity
	w           *world.World
	victim      *client
	damage      float64
	igniteTicks int32

	effects []effect.Instance

	custom     customName
	x, y, z    float64
	vx, vy, vz float64
}

func (h *arrowPlayerHit) shooterOf() (int32, *rules.Killer, *client) {
	id := h.arrow.arrow.OwnerID
	c := h.victim.srv.entityClient(id)
	return id, h.victim.srv.entityKiller(h.victim.theWorld(), id), c
}

type arrowMobHit struct {
	dodged bool

	refused  bool
	w        *world.World
	victimID int32
	kind     entity.MobType
	sound    protocol.SoundHolder
	volume   float32
	pitch    float32
	silent   bool
	causeID  int32

	wireCause int32
	directID  int32

	damageType registry.DamageType

	dealt, taken float64
	x, y, z      float64
	yaw          float32
	vx, vy, vz   float64
	kb           *mobKnockback
	health       []byte

	softened bool

	shaftSound *pendingSound

	shooter int32
	direct  string
	killed  []string

	weapon protocol.ItemStack
	thorns mobThorns

	ink *inkCloud

	effects  []splashMobTell
	watchers []uuid.UUID
}

func shooterIsPlayer(ownerID int32, clientsByID map[int32]*client) bool {
	_, ok := clientsByID[ownerID]
	return ok && ownerID != 0
}

func shooterCreative(ownerID int32, clientsByID map[int32]*client) bool {
	return creativeClient(clientsByID[ownerID])
}

// The caller holds the mob lock.
func (s *Server) arrowHurtMob(it *arrowEntity, dim *dimension, m *entity.Mob, ev entity.ArrowEvent, shooter entity.HurtSource, from *entity.HitSource) arrowMobHit {
	if m.Type == entity.TypeEnderDragon {
		m.AimDragonPart(int(ev.Target.EntityID - m.ID - 1))
		defer m.AimDragonPart(entity.DragonBody)
	}
	if m.DragonSitting() {
		it.arrow.FireTicks = 20
	}
	damageType := rules.DamageTypeArrow
	directType := int32(protocol.EntityTypeArrow)
	if it.arrow.Trident {
		damageType = rules.DamageTypeTrident
		directType = protocol.EntityTypeTrident
	}
	punch := rules.EnchantedKnockback(it.arrow.Weapon, &rules.EnchContext{
		DamageType:     damageType,
		Victim:         mobEntityType(m.Type),
		DirectAttacker: directType,
	}, 0)
	var hurt entity.HurtResult
	healthBefore := m.Health
	if it.arrow.FireTicks > 0 {
		m.PrimeSulfurByFireArrow()
	}
	oldVX, oldVY, oldVZ, oldImpulse := m.VX, m.VY, m.VZ, m.Impulse
	if it.arrow.Trident {
		hurt = m.HurtByTridentFrom(ev.Damage, ev.VX, ev.VZ, punch, shooter, from)
	} else {
		hurt = m.HurtByArrowFrom(ev.Damage, ev.VX, ev.VZ, punch, shooter, from)
	}
	if m.TookDodge() || (!hurt.Accepted && m.Type == entity.TypeEnderman) {
		if it.arrow.Trident {
			it.arrow.RestoreDealtDamage(true)
		}
		return arrowMobHit{damageType: damageType, dodged: true}
	}
	if !hurt.Accepted {
		if !it.arrow.Trident {
			it.arrow.Bounce(it.w)
		}
		if !hurt.BodyHurt {
			return arrowMobHit{damageType: damageType}
		}
	} else {
		m.BlowDirect = arrowTypeName(it)
		if !it.arrow.Trident && !it.piercingHit {
			it.arrow.Dead = true
			m.SetMetadataArrowCount(m.ArrowCount + 1)
		}
	}
	var shaftSound *pendingSound
	if hurt.Accepted && !it.arrow.Trident {
		snd := arrowHitSound(dim.w, it.arrow, ev.HitSound)
		snd.x, snd.y, snd.z = ev.X, ev.Y, ev.Z
		shaftSound = &snd
	}
	ent := dim.mobs.book[m]
	wireCause := it.arrow.ID + 1
	if it.arrow.OwnerID != 0 {
		wireCause = it.arrow.OwnerID + 1
	}
	hit := arrowMobHit{
		refused:    !hurt.Accepted,
		w:          dim.w,
		victimID:   m.ID,
		kind:       m.Type,
		sound:      mobSound(m, true),
		volume:     m.SoundVolume(),
		pitch:      m.VoicePitch(),
		silent:     m.Silent,
		causeID:    causeEntityID(&damageCause{entityID: it.arrow.OwnerID}),
		wireCause:  wireCause,
		directID:   it.arrow.ID + 1,
		damageType: damageType,
		dealt:      ev.Damage, taken: healthBefore - m.Health,
		x: ev.X, y: ev.Y, z: ev.Z,
		yaw: mobHurtYaw(entity.Player{X: ev.X, Y: ev.Y, Z: ev.Z}, m),
		vx:  m.VX, vy: m.VY, vz: m.VZ,
		kb:         s.holdMobKnockback(ent, it.uuid, oldVX, oldVY, oldVZ, oldImpulse),
		softened:   hurt.Softened,
		shaftSound: shaftSound,
		shooter:    it.arrow.OwnerID,
		direct:     arrowTypeName(it),
		weapon:     it.arrow.Weapon,
	}
	if hurt.Accepted {
		if shooter.Player && ent != nil {
			hit.thorns = mobRetaliations(ent, &rules.EnchContext{
				DamageType: damageType,
				Victim:     mobEntityType(m.Type), Attacker: protocol.EntityTypePlayer, DirectAttacker: directType,
			}, protocol.ItemStack{})
		}
		hit.killed = it.killedByArrow(!m.Alive(), m.Type.Name())
	}
	if ent != nil {
		hit.health = ent.syncHealth()
		hit.watchers = trackedWatchers(ent.tracked)
	}
	if hurt.Accepted {
		hit.ink = takeInk(m)
		for _, in := range arrowPostEffects(it) {
			m.EffectCause = effect.CauseArrow
			if ch, ok := m.AddEffect(in); ok && ent != nil {
				hit.effects = append(hit.effects, mobEffectTellOf(ent, []effect.Change{ch}))
			}
		}
	}
	return hit
}

func tridentCanTake(a *entity.Arrow, collector int32, creative bool) bool {
	if a.Dead || a.ShakeTicks > 0 {
		return false
	}
	stranger := a.OwnerID != 0 && collector != a.OwnerID
	if a.NoPhysics {
		return !stranger
	}
	if stranger || !a.InGround {
		return false
	}
	switch a.Pickup {
	case entity.PickupAllowed:
		return true
	case entity.PickupCreativeOnly:
		return creative
	}
	return false
}

func arrowWithinTouch(p player.Position, dims rules.PlayerDimensions, a *entity.Arrow) bool {
	half := dims.Width / 2
	growX, growY := 1.0, 0.5
	px0, px1 := p.X-half-growX, p.X+half+growX
	py0, py1 := p.Y-growY, p.Y+dims.Height+growY
	pz0, pz1 := p.Z-half-growX, p.Z+half+growX
	ax0, ax1 := a.X-entity.ArrowHalfSize, a.X+entity.ArrowHalfSize
	ay0, ay1 := a.Y, a.Y+entity.ArrowHeight
	az0, az1 := a.Z-entity.ArrowHalfSize, a.Z+entity.ArrowHalfSize
	return px0 <= ax1 && px1 >= ax0 && py0 <= ay1 && py1 >= ay0 && pz0 <= az1 && pz1 >= az0
}

func (s *Server) spawnArrow(w *world.World, x, y, z, vx, vy, vz float64,
	yaw, pitch float32, crit bool, baseDamage float64, pickup entity.ArrowPickup, ownerID int32, ownerUUID uuid.UUID,
	weapon protocol.ItemStack, fireTicks int32) int32 {
	return s.spawnArrowFrom(w, x, y, z, vx, vy, vz, yaw, pitch, crit, baseDamage, pickup, ownerID, ownerUUID,
		weapon, fireTicks, protocol.ItemStack{})
}

func (s *Server) spawnArrowFrom(w *world.World, x, y, z, vx, vy, vz float64,
	yaw, pitch float32, crit bool, baseDamage float64, pickup entity.ArrowPickup, ownerID int32, ownerUUID uuid.UUID,
	weapon protocol.ItemStack, fireTicks int32, ammo protocol.ItemStack) int32 {
	it := newArrowEntity(s, w, x, y, z, vx, vy, vz, yaw, pitch, crit, baseDamage, pickup, ownerID, ownerUUID, weapon, fireTicks)
	armArrow(it, ammo)
	s.launchArrowFrom(it, ammo, weapon)
	return it.arrow.ID
}

func (s *Server) launchArrowFrom(it *arrowEntity, ammo, weapon protocol.ItemStack) {
	if !ammo.Empty() && weapon.ItemID == ammo.ItemID {
		weapon = protocol.ItemStack{}
	}
	effects := len(ammo.Enchantments) > 0 || len(weapon.Enchantments) > 0
	it.spawning = effects
	if !s.launchArrow(it) || !effects {
		return
	}
	s.spawnEffects(spawnedProjectile{w: it.w, typ: it.entityType, body: it}, ammo, weapon)
}

func (s *Server) spawnEffects(p spawnedProjectile, ammo, weapon protocol.ItemStack) {
	defer p.body.spawned(s)
	s.projectileSpawned(ammo, p)
	s.projectileSpawned(weapon, p)
}

type spawnedProjectile struct {
	w    *world.World
	typ  int32
	body spawnedBody
}

// Call without the projectile kind's lock held.
type spawnedBody interface {
	spawnedTarget(s *Server) enchantTarget
	spawnedSnapshot(s *Server) *entitySnapshot
	spawned(s *Server)
}

type spawnedIgniter interface {
	ignite(s *Server, ticks int32)
}

func (it *arrowEntity) spawnedTarget(s *Server) enchantTarget {
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	a := it.arrow
	return enchantTarget{uuid: it.uuid, x: a.X, y: a.Y, z: a.Z, width: .5, height: .5, entityID: a.ID, causeID: a.OwnerID}
}

func (it *arrowEntity) spawnedSnapshot(s *Server) *entitySnapshot {
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	return s.arrowSnapshot(it, nil)
}

func (it *arrowEntity) spawned(s *Server) {
	s.arrowsMu.Lock()
	it.spawning = false
	s.arrowsMu.Unlock()
}

func (it *arrowEntity) ignite(s *Server, ticks int32) {
	s.arrowsMu.Lock()
	it.arrow.FireTicks = max(it.arrow.FireTicks, int(ticks))
	s.arrowsMu.Unlock()
}

func (s *Server) spawnedContext(p spawnedProjectile) *rules.EnchContext {
	t := p.body.spawnedTarget(s)
	origin := [3]float64{t.x, t.y, t.z}
	return &rules.EnchContext{
		Victim: p.typ,
		Rand:   s.levelRng,
		BodyOf: func() *rules.LootEntity {
			if load := snapshotLoot(p.body.spawnedSnapshot(s)); load != nil {
				return load()
			}
			return &rules.LootEntity{Type: registry.EntityType(p.typ).Name()}
		},
		Place: func(this bool) rules.EnchPlace {
			at := origin
			if this {
				t := p.body.spawnedTarget(s)
				at = [3]float64{t.x, t.y, t.z}
			}
			return enchPlaceAt(p.w, at[0], at[1], at[2])
		},
		LootWorld: func(loot *rules.LootContext) {
			s.fillLootOrigin(p.w, loot, origin)
		},
	}
}

func (s *Server) projectileSpawned(item protocol.ItemStack, p spawnedProjectile) {
	if len(item.Enchantments) == 0 {
		return
	}
	rules.VisitProjectileSpawned(item, func() *rules.EnchContext { return s.spawnedContext(p) }, func(e rules.LeveledEffect) {
		if ig, ok := p.body.(spawnedIgniter); ok && e.Effect.Duration != nil {
			ig.ignite(s, rules.IgniteTicks(float64(rules.EnchLevelValueAt(e.Effect.Duration, e.Level))))
		}
		s.applyPackEffects(p.w, e.Effect, e.Level, p.body.spawnedTarget(s))
	})
}

func armArrow(it *arrowEntity, ammo protocol.ItemStack) {
	if ammo.Empty() {
		return
	}
	if registry.Item(ammo.ItemID) == registry.ItemSpectralArrow {
		it.entityType = protocol.EntityTypeSpectralArrow
		it.arrow.GlowTicks = spectralArrowGlowTicks
	}
	if it.entityType == protocol.EntityTypeArrow {
		it.arrow.Effect = pickupEffect(ammo)
	}
	ammo.Count = 1
	it.arrow.PickupStack = ammo
}

func (s *Server) spawnTrident(w *world.World, x, y, z, vx, vy, vz float64,
	yaw, pitch float32, pickup entity.ArrowPickup, ownerID int32, ownerUUID uuid.UUID,
	stack protocol.ItemStack) int32 {
	id := s.nextEntity()
	it := &arrowEntity{
		arrow:      entity.NewTrident(id, x, y, z, vx, vy, vz, pickup, ownerID, stack, s.entitySeed(id), entityItemEnchContext(w, x, y, z, protocol.EntityTypeTrident)),
		uuid:       uuid.New(),
		w:          w,
		entityType: protocol.EntityTypeTrident,
		sentVX:     vx, sentVY: vy, sentVZ: vz,
		ownerUUID: ownerUUID,
	}
	it.arrow.Yaw, it.arrow.Pitch = yaw, pitch
	it.arrow.Foil = tridentFoil(&stack)
	s.launchArrowFrom(it, protocol.ItemStack{}, stack)
	return it.arrow.ID
}

func newArrowEntity(s *Server, w *world.World, x, y, z, vx, vy, vz float64,
	yaw, pitch float32, crit bool, baseDamage float64, pickup entity.ArrowPickup, ownerID int32, ownerUUID uuid.UUID,
	weapon protocol.ItemStack, fireTicks int32) *arrowEntity {
	identity := uuid.New()
	id := s.nextEntity()
	it := &arrowEntity{
		arrow: entity.NewArrow(id, x, y, z, vx, vy, vz,
			crit, baseDamage, pickup, ownerID, s.entitySeed(id)),
		uuid:       identity,
		w:          w,
		entityType: protocol.EntityTypeArrow,
		sentVX:     vx, sentVY: vy, sentVZ: vz,
		ownerUUID: ownerUUID,
	}
	it.arrow.Yaw, it.arrow.Pitch = yaw, pitch
	it.arrow.Weapon = weapon
	it.arrow.FireTicks = int(fireTicks)
	return it
}

func (s *Server) summonArrow(w *world.World, name string, x, y, z float64, tag nbt.Compound) (*arrowEntity, error) {
	compound := summonTag(tag, name, x, y, z)
	if woken, fresh := s.wakeChunkOnce(s.dimensionOfWorld(w),
		world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}); fresh {
		s.registerWake(woken)
	}
	pos := world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}
	w.Acquire(pos)
	it := arrowOfTag(s, w, compound)
	w.Release(pos)
	if it == nil {
		return nil, errNotSimulated
	}
	if s.summonDuplicate(it.uuid) {
		return nil, command.ErrDuplicateUUID
	}
	it.arrow.OwnerID = s.resolveOwner(it.ownerUUID)
	it.arrow.SetPos(x, y, z)
	s.registerArrow(it)
	return it, nil
}

func (s *Server) registerArrow(it *arrowEntity) {
	arrowFirstTick(it)
	arrowTracker.register(s, it)
}

func arrowFirstTick(it *arrowEntity) {
	it.tickCount = 1
}

func arrowPairing(it *arrowEntity) []outbound {
	return spawnAndMetadata(arrowSpawnPayload(it), arrowMetadataPayload(it))
}

func arrowSpawnPayload(it *arrowEntity) []byte {
	a := it.arrow
	return spawnEntityPayload(spawnEntity{
		id: a.ID, uuid: it.uuid, typ: it.entityType,
		x: a.X, y: a.Y, z: a.Z,
		vx: a.VX, vy: a.VY, vz: a.VZ,
		pitch: encodeAngle(a.Pitch),
		yaw:   encodeAngle(a.Yaw),
		data:  a.OwnerID,
	})
}

func (s *Server) arrowPickup(p arrowPickup) {
	c := p.collector
	it := p.arrow
	a := it.arrow

	s.arrowsMu.Lock()
	gone := a.Dead
	s.arrowsMu.Unlock()
	if gone {
		return
	}
	if !s.mayPickUpArrow(c, it) {
		return
	}

	var slots [][]byte
	var visible bool
	creative := c.player.GameMode() == protocol.GameModeCreative
	addsStack := a.Pickup == entity.PickupAllowed
	taken := a.Pickup != entity.PickupDisallowed
	if a.Pickup == entity.PickupCreativeOnly {
		taken = creative
	}
	if !taken && a.Trident && a.NoPhysics && a.OwnerID != 0 && c.player.EntityID == a.OwnerID {
		addsStack = true
	}
	if addsStack {
		stack := protocol.ItemStack{}
		if a.Trident {
			stack = a.Weapon
		} else if !a.PickupStack.Empty() {
			stack = a.PickupStack
		} else {
			item := registry.ItemArrow
			if it.entityType == protocol.EntityTypeSpectralArrow {
				item = registry.ItemSpectralArrow
			}
			stack = protocol.ItemStack{ItemID: int32(item), Count: 1}
		}
		if !stack.Empty() {
			c.player.Inventory(func(inv *player.Inventory) {
				left, changed := inv.Add(stack)
				taken = left == 0 || creative
				for _, slot := range changed {
					slots = append(slots, playerWindowSlotOf(inv, slot))
					visible = visible || player.VisibleSlot(inv, slot)
				}
			})
			if taken {
				for _, slot := range slots {
					c.send(protocol.IDPlayContainerSlot, slot)
				}
				if visible {
					c.broadcastEquipment()
				}
			}
		}
	}

	s.arrowsMu.Lock()
	if taken {
		a.Dead = true
		s.arrowHasDead = true
	}
	s.arrowsMu.Unlock()
	if !taken {
		return
	}

	s.arrowsMu.Lock()
	watchers := trackedWatchers(it.tracked)
	s.arrowsMu.Unlock()
	s.tellPickup(it.w, watchers, c, pickupItemPayload(a.ID, c.player.EntityID, 1))
	s.entityDestroyed(it.uuid)
	s.broadcastWorld(it.w, protocol.IDPlayRemoveEntities,
		removeEntitiesPayload([]int32{a.ID}))
}

func projectileUnhittable(c *client) bool {
	return c.player.GameMode() == protocol.GameModeSpectator
}

func (s *Server) killArrow(it *arrowEntity) {
	s.arrowsMu.Lock()
	it.arrow.Dead = true
	s.arrowHasDead = true
	held := it.held
	s.arrowsMu.Unlock()
	s.entityDestroyed(it.uuid)
	if !held {
		s.broadcastWorld(it.w, protocol.IDPlayRemoveEntities,
			removeEntitiesPayload([]int32{it.arrow.ID}))
	}
}

func (s *Server) spendArrow(it *arrowEntity) {
	if !it.piercingHit {
		s.killArrow(it)
	}
}

func (s *Server) teleportArrow(it *arrowEntity, to player.Position, by string) {
	arrowTracker.teleport(s, it, func() {
		it.arrow.SetPos(to.X, to.Y, to.Z)
		it.arrow.VX, it.arrow.VY, it.arrow.VZ = 0, 0, 0
	})
	logTeleported("arrow", to, by)
}

// Hold the arrow lock while saving a registered arrow.
func (s *Server) arrowTwinAt(it *arrowEntity, to *dimension, pos player.Position) *arrowEntity {
	twin := arrowOfTag(s, to.w, arrowTag(it).Entries())
	if twin == nil {
		return nil
	}
	twin.arrow.SetPos(pos.X, pos.Y, pos.Z)
	return twin
}

func (s *Server) portalTwinOfArrow(it *arrowEntity, to *dimension, arrival world.SpawnPos, kind rules.PortalKind, exitAxis [2]int32) *arrowEntity {
	twin := s.arrowTwinAt(it, to, standingAt(arrival))
	if twin == nil {
		return nil
	}
	if turn := portalTurnAt(it.w, kind, player.Position{X: it.arrow.X, Y: it.arrow.Y, Z: it.arrow.Z, Yaw: twin.arrow.Yaw}, exitAxis); turn != 0 {
		twin.arrow.Yaw += turn
	}
	return twin
}

func (s *Server) finishArrowTravel(it *arrowEntity, kind rules.PortalKind) {
	pos := player.Position{X: it.arrow.X, Y: it.arrow.Y, Z: it.arrow.Z}
	s.crossPortal(it.w, it.arrow.ID, pos, kind, func(to *dimension, spot world.SpawnPos, exitAxis [2]int32) func() {
		twin := s.portalTwinOfArrow(it, to, spot, kind, exitAxis)
		if twin == nil {
			slog.Error("could not carry an arrow across a portal")
			return nil
		}
		return func() {
			twin.arrow.OwnerID = s.resolveOwner(twin.ownerUUID)
			s.registerArrow(twin)
			slog.Debug("arrow travelled through a portal",
				"to", to.name, "x", twin.arrow.X, "y", twin.arrow.Y, "z", twin.arrow.Z)
		}
	}, func() {
		s.arrowsMu.Lock()
		s.arrows = append(s.arrows, it)
		arrowTracker.file(s, it)
		s.arrowsMu.Unlock()
	})
}

type arrowCauldron struct {
	w       *world.World
	x, y, z int32
}

func arrowTypeName(it *arrowEntity) string {
	switch {
	case it.arrow.Trident:
		return "minecraft:trident"
	case it.entityType == protocol.EntityTypeSpectralArrow:
		return "minecraft:spectral_arrow"
	}
	return "minecraft:arrow"
}

func (it *arrowEntity) killedByArrow(died bool, victim string) []string {
	if it.arrow.Trident {
		return nil
	}
	switch {
	case it.piercingHit:
		if died {
			it.pierced = append(it.pierced, victim)
		}
		return append([]string{}, it.pierced...)
	case died:
		return []string{victim}
	}
	return nil
}

func (s *Server) arrowHitAdvancements(shooter *client, direct string, killed []string, weapon protocol.ItemStack, victim *advancement.Entity) {
	if shooter == nil {
		return
	}
	if progress := shooter.advancements.Load(); progress != nil {
		now := time.Now()
		progress.PlayerHurtProjectile(direct, now)
		if victim != nil {
			progress.PlayerHurtEntity(*victim, now)
		}
		if killed != nil {
			progress.KilledByArrow(killed, weapon, now)
		}
	}
}

func (t *mobDimTick) shotArrow(fx *mobEffects, ev entity.MobEvent) {
	h, w := t.h, t.w
	shot := mobShot{
		w: w, shooter: ev.Mob.ID,
		x: ev.X, y: ev.Y, z: ev.Z,
		vx: ev.VX, vy: ev.VY, vz: ev.VZ,
		damage:   ev.Damage,
		effect:   ev.Effect,
		weapon:   ev.Mob.MainHand,
		crossbow: ev.Crossbow,
		trident:  ev.Kind == entity.MobThrewTrident,
	}
	if shot.trident && registry.Item(shot.weapon.ItemID) != registry.ItemTrident {
		shot.weapon = protocol.ItemStack{ItemID: int32(registry.ItemTrident), Count: 1}
	}
	if shot.crossbow {
		shot.weapon = ev.Stack
		shot.ammo = ev.Ammo
	} else if !shot.trident && registry.Item(shot.weapon.ItemID) != registry.ItemBow {
		shot.weapon = ev.Mob.OffHand
	}
	if ev.Mob.Type == entity.TypeWitherSkeleton {
		shot.fireTicks = rules.IgniteTicks(100)
	}
	if ent, ok := h.book[ev.Mob]; ok {
		shot.shooterUUID = ent.uuid
	}
	fx.shots = append(fx.shots, shot)
}

func (s *Server) spawnMobShot(shot mobShot) {
	if shot.trident {
		yaw, pitch := entity.ArrowAngles(shot.vx, shot.vy, shot.vz)
		s.spawnTrident(shot.w, shot.x, shot.y, shot.z, shot.vx, shot.vy, shot.vz, yaw, pitch,
			entity.PickupDisallowed, shot.shooter, shot.shooterUUID, shot.weapon)
		return
	}
	var ammo protocol.ItemStack
	if shot.ammo != nil {
		ammo = *shot.ammo
	}
	if isFireworkRocket(ammo) {
		s.spawnCrossbowRocket(shot.w, ammo, shot.x, shot.y, shot.z, shot.vx, shot.vy, shot.vz,
			shot.shooter, shot.shooterUUID, true)
		return
	}
	yaw, pitch := entity.ArrowAngles(shot.vx, shot.vy, shot.vz)
	pickup := entity.PickupDisallowed
	if ammo.Intangible {
		pickup = entity.PickupCreativeOnly
	}
	it := newArrowEntity(s, shot.w, shot.x, shot.y, shot.z, shot.vx, shot.vy, shot.vz, yaw, pitch,
		false, shot.damage, pickup, shot.shooter, shot.shooterUUID,
		shot.weapon, shot.fireTicks)
	it.arrow.Effect = shot.effect
	armArrow(it, ammo)
	if shot.crossbow {
		it.arrow.HitSound = crossbowHitSound
		it.arrow.PierceLevel = rules.PiercingLevel(shot.weapon, ammo, &rules.EnchContext{Rand: s.levelRng})
	}
	s.launchArrowFrom(it, ammo, shot.weapon)
}

func (s *Server) mayPickUpArrow(c *client, it *arrowEntity) bool {
	if s.plugins == nil || !s.plugins.Has(pluginruntime.PlayerPickupArrow) {
		return true
	}
	a := it.arrow
	creative := c.player.GameMode() == protocol.GameModeCreative
	if !a.CanPickUp(creative) && (!a.Trident || !a.NoPhysics || a.OwnerID == 0 || c.player.EntityID != a.OwnerID) {
		return true
	}
	e := &plugin.PlayerPickupArrowEvent{Player: c.pluginSelf(), Arrow: pluginEntity{id: it.uuid}}
	s.firePluginEvent(e)
	return !e.Cancelled() && !a.Dead
}
