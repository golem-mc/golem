package server

import (
	"log/slog"
	"maps"
	"math"
	"math/rand"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// Thrown projectiles share arrowsMu. Send packets after releasing it.

type thrownEntity struct {
	throwable *entity.Thrown
	w         *world.World
	uuid      uuid.UUID
	stack     protocol.ItemStack
	look      entityLook

	toldFire bool

	bodyTrack[struct{}]
	shotMark

	// arrowsMu guards tags and custom.
	tags nbt.StringSet

	custom customName

	invulnerable bool

	variant string

	firstPass bool

	ownerUUID uuid.UUID

	targetUUID uuid.UUID

	portal rules.EntityPortal

	holdWorld *world.World
	holdPos   world.ChunkPos
	holdRenew int64
	holding   bool
}

var thrownTracker = trackedKind[*thrownEntity, struct{}]{
	trackWorldChunks: true,
	invalidatePiston: func(dim *dimension) { dim.pistons.thrown.built = false },
	pistonBit:        pistonThrown,
	admitsType: func(typ string) bool {
		t, ok := registry.EntityTypeByName(typ)
		if !ok {
			return false
		}
		_, ok = savedThrownKind(int32(t))
		return ok
	},
	rangeChunks: registry.EntityTypeSnowball.Size().TrackingRange,
	interval:    registry.EntityTypeSnowball.Size().UpdateInterval,
	rangeOf:     func(it *thrownEntity) int { return it.throwable.Kind.Size().TrackingRange },
	intervalOf:  func(it *thrownEntity) int { return it.throwable.Kind.Size().UpdateInterval },
	lock:        func(s *Server) *sync.Mutex { return &s.arrowsMu },
	list:        func(s *Server) *[]*thrownEntity { return &s.thrown },
	chunks:      func(s *Server) *entity.ChunkIndex[*thrownEntity] { return &s.thrownChunks },
	filing:      func(it *thrownEntity) *entity.Filing { return &it.throwable.Filing },
	uuid:        func(it *thrownEntity) uuid.UUID { return it.uuid },
	track:       func(it *thrownEntity) *bodyTrack[struct{}] { return &it.bodyTrack },
	world:       func(it *thrownEntity) *world.World { return it.w },
	id:          func(it *thrownEntity) int32 { return it.throwable.ID },
	dead:        func(it *thrownEntity) bool { return it.throwable.Dead },
	crossed: func(s *Server, it *thrownEntity, at player.Position) {
		it.throwable.VX, it.throwable.VY, it.throwable.VZ = 0, 0, 0
		it.throwable.OwnerID = s.resolveOwner(it.ownerUUID)
	},
	pose: func(it *thrownEntity) bodyPose {
		return bodyPose{x: it.throwable.X, y: it.throwable.Y, z: it.throwable.Z}
	},
	pairing: thrownPairing,
	delta:   func(it *thrownEntity) []byte { return it.frozenDelta(it.throwable.ID, it.throwable.TicksFrozen) },
}

const (
	thrownPower       = 1.5
	thrownInaccuracy  = 1.0
	thrownPotionPower = 0.5

	thrownBottlePower = 0.7

	thrownBottleColour = -13083194
	thrownPotionLift   = 20.0
)

const (
	thrownSoundVolume = 0.5
)

const (
	windChargeRadius    = 1.2
	windChargeKnockback = 1.22

	windChargeFaceOffset = 0.25

	windChargeCullAbove = 30
)

type windBurst struct {
	w         *world.World
	id        int32
	uuid      uuid.UUID
	custom    customName
	ownerID   int32
	ownerUUID uuid.UUID
	rng       *rand.Rand
	radius    float64
	breeze    bool
	x, y, z   float64
}

type windPlayerHit struct {
	victim  *client
	ownerID int32

	ownerMob bool
	id       int32
	uuid     uuid.UUID
	custom   customName
	kind     entity.ThrownKind
	x, y, z  float64
	damage   float64

	vx, vz float64
}

func windChargeResistanceOf(w *world.World) func(bx, by, bz int32) (float64, bool) {
	return func(bx, by, bz int32) (float64, bool) {
		if registry.BlockOf(w.BlockAt(bx, by, bz)).InTag(registry.TagIDBlocksWindChargeExplosions) {
			return 3600000, true
		}
		return -0.3, true
	}
}

func (c *client) handleUseThrown(hand int32) bool {
	if c.player.Vitals().Dead {
		return false
	}
	mode := c.player.GameMode()
	if mode == protocol.GameModeSpectator {
		return false
	}
	held := c.heldItem(hand)
	item := registry.Item(held.ItemID)
	var kind entity.ThrownKind
	var sound registry.Sound
	var soundCategory int32
	switch item {
	case registry.ItemEgg, registry.ItemBrownEgg, registry.ItemBlueEgg:
		kind = entity.ThrownEgg
		sound = registry.SoundEntityEggThrow
		soundCategory = protocol.SoundCategoryPlayer
	case registry.ItemSnowball:
		kind = entity.ThrownSnowball
		sound = registry.SoundEntitySnowballThrow
		soundCategory = protocol.SoundCategoryNeutral
	case registry.ItemSplashPotion:
		kind = entity.ThrownSplashPotion
		sound = registry.SoundEntitySplashPotionThrow
		soundCategory = protocol.SoundCategoryPlayer
	case registry.ItemLingeringPotion:
		kind = entity.ThrownLingeringPotion
		sound = registry.SoundEntityLingeringPotionThrow
		soundCategory = protocol.SoundCategoryNeutral
	case registry.ItemExperienceBottle:
		kind = entity.ThrownExperienceBottle
		sound = registry.SoundEntityExperienceBottleThrow
		soundCategory = protocol.SoundCategoryNeutral
	case registry.ItemEnderPearl, registry.ItemWindCharge:
		kind = entity.ThrownEnderPearl
		sound = registry.SoundEntityEnderPearlThrow
		if item == registry.ItemWindCharge {
			kind = entity.ThrownWindCharge
			sound = registry.SoundEntityWindChargeThrow
		}
		soundCategory = protocol.SoundCategoryNeutral
	default:
		return false
	}
	pos := c.player.Position()
	seed := c.srv.levelRng.Int63()
	movement := c.player.KnownMovement()
	rideX, rideY, rideZ := movement.X, 0.0, movement.Z
	if !pos.OnGround {
		rideY = movement.Y
	}
	spawnBelow := entity.ThrownSpawnBelow
	if kind == entity.ThrownWindCharge {
		spawnBelow = 0
	}
	id := c.srv.spawnThrown(kind, c.theWorld(),
		pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight-spawnBelow, pos.Z,
		pos.Yaw, pos.Pitch, rideX, rideY, rideZ,
		c.player.EntityID, c.player.UUID, seed,
		held)
	pitchRng := entity.NewDice(seed)
	c.srv.broadcastSoundID(c.theWorld(), sound, soundCategory,
		pos.X, pos.Y, pos.Z, thrownSoundVolume,
		float32(0.4/(pitchRng.Float64()*0.4+0.8)))
	c.awardItemStat(registry.StatTypeUsed, held.ItemID, 1)
	if mode != protocol.GameModeCreative {
		if err := c.consumeHeld(hand); err != nil {
			return false
		}
	}
	if id != 0 {
		c.useSwing = swingPredicted
	}
	return id != 0
}

type thrownLanding struct {
	w         *world.World
	hit       entity.BlockHit
	ownerUUID uuid.UUID
}

func (s *Server) spawnThrown(kind entity.ThrownKind, w *world.World,
	x, y, z float64, yaw, pitch float32, rideX, rideY, rideZ float64, ownerID int32, ownerUUID uuid.UUID, seed int64, stack protocol.ItemStack) int32 {
	if stack.ItemID == 0 {
		return 0
	}
	rolls := entity.NewRolls(seed)
	aimX, aimY, aimZ := entity.LookVector(yaw, pitch)
	power, inaccuracy := thrownPower, thrownInaccuracy
	if kind.IsPotion() {
		power = thrownPotionPower
		aimY = liftedAimY(pitch)
	}
	if kind == entity.ThrownExperienceBottle {
		power = thrownBottlePower
		aimY = liftedAimY(pitch)
	}
	vx, vy, vz := entity.ShootVelocity(aimX, aimY, aimZ, power, inaccuracy, rolls.Rand)
	spawnYaw, spawnPitch := entity.ArrowAngles(vx, vy, vz)
	return s.standThrown(kind, w, x, y, z, vx+rideX, vy+rideY, vz+rideZ, spawnYaw, spawnPitch, ownerID, ownerUUID, seed, rolls, stack)
}

func (s *Server) standThrown(kind entity.ThrownKind, w *world.World, x, y, z, vx, vy, vz float64,
	spawnYaw, spawnPitch float32, ownerID int32, ownerUUID uuid.UUID, seed int64, rolls *entity.Rolls, stack protocol.ItemStack) int32 {
	thrown := entity.NewThrown(s.nextEntity(), kind, x, y, z, vx, vy, vz, ownerID, seed)
	thrown.Yaw, thrown.Pitch = spawnYaw, spawnPitch
	thrown.Rand, thrown.RandSrc = rolls.Rand, rolls.Src
	it := thrownShell(thrown, w, ownerUUID, stack)
	if it == nil {
		return 0
	}
	s.launchThrown(it)
	return it.throwable.ID
}

func (s *Server) spawnMobPotion(throw mobPotionThrow) {
	potion, known := registry.PotionID(throw.potion)
	if !known {
		return
	}
	stack := protocol.ItemStack{ItemID: int32(registry.ItemSplashPotion), Count: 1}
	stack.SetPotion(potion)
	seed := s.levelRng.Int63()
	yaw, pitch := entity.ArrowAngles(throw.vx, throw.vy, throw.vz)
	s.standThrown(entity.ThrownSplashPotion, throw.w, throw.x, throw.y, throw.z,
		throw.vx, throw.vy, throw.vz, yaw, pitch, throw.thrower, throw.throwerUUID, seed,
		entity.NewRolls(seed), stack)
}

func liftedAimY(pitch float32) float64 {
	return -math.Sin((float64(pitch) - thrownPotionLift) * math.Pi / 180)
}

func thrownShell(thrown *entity.Thrown, w *world.World, ownerUUID uuid.UUID, stack protocol.ItemStack) *thrownEntity {
	if _, ok := registry.ItemName(stack.ItemID); !ok {
		return nil
	}
	stack.Count = 1
	variant := ""
	if !stack.Removes(protocol.DataComponentChickenVariant) {
		variant = eggVariantOfItem(registry.Item(stack.ItemID))
	}
	return &thrownEntity{
		throwable: thrown,
		w:         w,
		uuid:      uuid.New(),
		stack:     stack,
		variant:   variant,
		firstPass: true,
		ownerUUID: ownerUUID,
	}
}

func summonThrownKind(name string) (entity.ThrownKind, string) {
	switch name {
	case "minecraft:breeze_wind_charge":
		return entity.ThrownBreezeWindCharge, "minecraft:wind_charge"
	case "minecraft:wind_charge":
		return entity.ThrownWindCharge, "minecraft:wind_charge"
	case "minecraft:shulker_bullet":
		return entity.ThrownShulkerBullet, "minecraft:shulker_shell"
	case "minecraft:llama_spit":
		return entity.ThrownLlamaSpit, "minecraft:shulker_shell"
	case "minecraft:snowball":
		return entity.ThrownSnowball, "minecraft:snowball"
	case "minecraft:ender_pearl":
		return entity.ThrownEnderPearl, "minecraft:ender_pearl"
	case "minecraft:splash_potion":
		return entity.ThrownSplashPotion, "minecraft:splash_potion"
	case "minecraft:lingering_potion":
		return entity.ThrownLingeringPotion, "minecraft:lingering_potion"
	case "minecraft:experience_bottle":
		return entity.ThrownExperienceBottle, "minecraft:experience_bottle"
	case "minecraft:small_fireball":
		return entity.ThrownSmallFireball, "minecraft:fire_charge"
	case "minecraft:fireball":
		return entity.ThrownLargeFireball, "minecraft:fire_charge"
	case "minecraft:dragon_fireball":
		return entity.ThrownDragonFireball, "minecraft:fire_charge"
	case "minecraft:wither_skull":
		return entity.ThrownWitherSkull, "minecraft:wither_skeleton_skull"
	}
	return entity.ThrownEgg, "minecraft:egg"
}

func (s *Server) summonThrown(w *world.World, name string, x, y, z float64, tag nbt.Compound) (*thrownEntity, error) {
	kind, item := summonThrownKind(name)
	stack, ok := registry.ItemID(item)
	if !ok {
		return nil, errNotSimulated
	}
	stackOf := protocol.ItemStack{ItemID: stack, Count: 1}
	tagged := maps.Clone(tag)
	if tagged == nil {
		tagged = nbt.Compound{}
	}
	if item, carried := nbt.Get[nbt.Compound](tagged, "Item"); carried && kind != entity.ThrownLlamaSpit {
		if id, ok := nbt.Get[nbt.String](item, "id"); ok {
			item = maps.Clone(item)
			item["id"] = nbt.String(registry.Qualify(string(id)))
		}
		if read, reads := registry.StoredStack(item); reads {
			read.Count = 1
			stackOf = read
		}
	}
	identity, live := entityUUIDOfTag(tagged)
	if !live {
		identity = uuid.New()
	}
	if s.summonDuplicate(identity) {
		return nil, command.ErrDuplicateUUID
	}
	it, err := s.thrownOfFields(w, kind, stackOf, identity, x, y, z, s.resolveOwner(entityUUIDFieldOf(tagged, "Owner")), tagged)
	if err != nil {
		return nil, err
	}
	s.registerThrown(it)
	return it, nil
}

func savedThrownKind(typ int32) (entity.ThrownKind, bool) {
	switch typ {
	case protocol.EntityTypeSnowball:
		return entity.ThrownSnowball, true
	case protocol.EntityTypeEgg:
		return entity.ThrownEgg, true
	case protocol.EntityTypeEnderPearl:
		return entity.ThrownEnderPearl, true
	case protocol.EntityTypeSplashPotion:
		return entity.ThrownSplashPotion, true
	case protocol.EntityTypeLingeringPotion:
		return entity.ThrownLingeringPotion, true
	case protocol.EntityTypeExperienceBottle:
		return entity.ThrownExperienceBottle, true
	case protocol.EntityTypeBreezeWindCharge:
		return entity.ThrownBreezeWindCharge, true
	case protocol.EntityTypeWindCharge:
		return entity.ThrownWindCharge, true
	case protocol.EntityTypeSmallFireball:
		return entity.ThrownSmallFireball, true
	case protocol.EntityTypeFireball:
		return entity.ThrownLargeFireball, true
	case protocol.EntityTypeDragonFireball:
		return entity.ThrownDragonFireball, true
	case protocol.EntityTypeWitherSkull:
		return entity.ThrownWitherSkull, true
	case protocol.EntityTypeShulkerBullet:
		return entity.ThrownShulkerBullet, true
	case protocol.EntityTypeLlamaSpit:
		return entity.ThrownLlamaSpit, true
	}
	return 0, false
}

func thrownIsSaved(it *thrownEntity) bool {
	_, ok := savedThrownKind(it.throwable.Kind.EntityType())
	return ok
}

func (s *Server) thrownOfTag(w *world.World, kind entity.ThrownKind, id string, compound nbt.Compound) *thrownEntity {
	x, y, z, ok := entityPositionOfTag(compound)
	if !ok {
		return nil
	}
	identity, ok := entityUUIDOfTag(compound)
	if !ok {
		return nil
	}
	stack, ok := storedItemStackOf(compound)
	if kind == entity.ThrownLlamaSpit || !ok || stack.Empty() {
		item, found := registry.ItemID(thrownDefaultItem(kind, id))
		if !found {
			return nil
		}
		stack = protocol.ItemStack{ItemID: item, Count: 1}
	}
	it, err := s.thrownOfFields(w, kind, stack, identity, x, y, z, 0, compound)
	if err != nil {
		return nil
	}
	return it
}

func (s *Server) thrownOfFields(w *world.World, kind entity.ThrownKind, stackOf protocol.ItemStack,
	identity uuid.UUID, x, y, z float64, ownerID int32, tagged nbt.Compound) (*thrownEntity, error) {
	vx, vy, vz := entityMotionOfTag(tagged)
	eid := s.nextEntity()
	ownerUUID := entityUUIDFieldOf(tagged, "Owner")
	thrown := entity.NewThrown(eid, kind, x, y, z, vx, vy, vz, ownerID, s.entitySeed(eid))
	thrown.Yaw, thrown.Pitch = entityRotationOfTag(tagged)
	thrown.NoGravity = nbt.BoolField(tagged, "NoGravity")
	thrown.LeftOwner = nbt.BoolField(tagged, "LeftOwner")
	thrown.FireTicks = fireOfTag(tagged)
	thrown.TicksFrozen = ticksFrozenOfTag(tagged)
	readFireballFields(thrown, tagged)
	targetUUID := readBulletFields(thrown, tagged)
	it := thrownShell(thrown, w, ownerUUID, stackOf)
	if it == nil {
		return nil, errNotSimulated
	}
	it.targetUUID = targetUUID
	it.portal.Cooldown = portalCooldownOf(tagged)
	it.shot = nbt.BoolField(tagged, "HasBeenShot")
	it.invulnerable = nbt.BoolField(tagged, "Invulnerable")
	it.uuid = identity
	it.tags.Reset(tagsOfTag(tagged))
	it.custom = customNameOfTag(tagged)
	it.look = entityLookOf(tagged)
	thrown.Silent, it.look.silent = it.look.silent, false
	return it, nil
}

func (s *Server) registerThrown(it *thrownEntity) {
	s.resolveBulletTarget(it)
	thrownTracker.register(s, it)
	s.thrownRegistered(it)
}

func (s *Server) thrownRegistered(it *thrownEntity) {
	if it.throwable.Kind == entity.ThrownEnderPearl {
		s.followPearlHold(it)
	}
}

func thrownPairing(it *thrownEntity) []outbound {
	return spawnAndMetadata(thrownSpawnPayload(it), thrownMetadataPayload(it, false))
}

type thrownBreak struct {
	w       *world.World
	id      int32
	uuid    uuid.UUID
	kind    entity.ThrownKind
	x, y, z float64
	chicks  int

	owner uuid.UUID

	silent bool

	blockHit entity.BlockHit
	onBlock  bool

	variant string

	yaw float32

	potion *potionBreak

	xp               int
	dirX, dirY, dirZ float64
}

type potionBreak struct {
	instant bool
	colour  int32

	water bool

	waterPlayers []*client
	waterMobs    []waterDouse

	waterHurts []thrownMobHit

	instantHurts []thrownMobHit

	mobs []splashMobTell

	players         []splashPlayerTell
	mannequins      []mannequinEffectTell
	waterMannequins []*mannequinEntity

	cloud []effect.Instance

	contents protocol.PotionContents

	ownerUUID uuid.UUID

	stack protocol.ItemStack

	splash        bool
	pending       []pendingSplash
	brewed        []effect.Instance
	durationScale float32

	cloudX, cloudY, cloudZ float64
}

type waterDouse struct {
	w       *world.World
	kind    entity.MobType
	x, y, z float64
}

type splashMobTell struct {
	effects  []outbound
	watchers []uuid.UUID

	riderEffects []outbound
	riders       []*client
}

// Hold mobsMu while gathering the effect update.
func mobEffectTell(dim *dimension, m *entity.Mob, changes []effect.Change) (splashMobTell, bool) {
	ent := dim.mobs.book[m]
	if ent == nil || len(changes) == 0 {
		return splashMobTell{}, false
	}
	return mobEffectTellOf(ent, changes), true
}

func mobEffectTellOf(ent *mobEntity, changes []effect.Change) splashMobTell {
	tell := splashMobTell{effects: mobEffectTells(ent, changes),
		riderEffects: riderEffectPackets(ent.mob.ID, changes), riders: ent.playersAboard()}
	for id := range ent.tracked.all() {
		tell.watchers = append(tell.watchers, id)
	}
	return tell
}

type splashPlayerTell struct {
	c *client

	effects []effect.Instance
	scale   float64
	src     instantSource
}

type instantSource struct {
	ownerID, bodyID int32
	ownerUUID       uuid.UUID
	ownerIsPlayer   bool

	ownerMob      bool
	ownerCreative bool
	thrown        bool

	bodyName string

	bodyX, bodyZ float64
}

func landMobEffects(dim *dimension, w *world.World, m *entity.Mob, effects []effect.Instance, scale, fromX, fromZ float64, src instantSource) (hits []thrownMobHit, changes []effect.Change) {
	changes = landLivingEffects(mobEntityType(m.Type), effects, scale, m.AddEffect, m.Heal, func(in effect.Instance, amount float64) {
		if m.OwnsHarming(in, src.ownerID) {
			return
		}
		owner := entity.HurtSource{ID: src.ownerID, UUID: src.ownerUUID, Living: src.ownerMob || src.ownerIsPlayer, Player: src.ownerIsPlayer, Creative: src.ownerCreative}
		if hurt := m.HurtByInstantMagic(amount, fromX, fromZ, owner, src.thrown); hurt.BodyHurt || hurt.Accepted {
			hits = append(hits, bodyMobHitOf(dim, w, src.ownerID, src.bodyID, m, rules.DamageTypeIndirectMagic, hurt.Softened, true))
		}
	})
	return hits, changes
}

func landLivingEffects(typ int32, effects []effect.Instance, scale float64, add func(effect.Instance) (effect.Change, bool), heal func(float64), harm func(effect.Instance, float64)) (changes []effect.Change) {
	for _, in := range effects {
		if !registry.MobEffectOf(in.ID).Instant {
			if ch, ok := add(in); ok {
				changes = append(changes, ch)
			}
			continue
		}
		if !rules.IsHealOrHarm(in.ID) {
			continue
		}
		amount, hurt := rules.InstantEffect(typ, in.ID, in.Amplifier, scale)
		if !hurt {
			heal(amount)
			continue
		}
		harm(in, amount)
	}
	return changes
}

// Hold mobsMu while gathering the potion's effect changes.
func (s *Server) potionBreakOf(it *thrownEntity, dim *dimension, mobsByID map[int32]*entity.Mob,
	clientsByID map[int32]*client, targets []entity.ArrowTarget, mannequinsByID map[int32]*mannequinEntity) *potionBreak {
	contents, _ := it.stack.PotionContentsOf()
	shl := &potionBreak{
		stack:     it.stack,
		instant:   rules.InstantBrewing(contents),
		colour:    rules.PotionColour(contents),
		contents:  contents,
		ownerUUID: it.ownerUUID,
	}
	if rules.PotionIsWater(contents) {
		shl.water = true
		for _, target := range it.throwable.WaterHits(it.throwable.X, it.throwable.Y, it.throwable.Z, targets) {
			if target.Type == protocol.EntityTypeMannequin {
				shl.waterMannequins = append(shl.waterMannequins, mannequinsByID[target.EntityID])
				continue
			}
			if m := mobsByID[target.EntityID]; m != nil {
				m.Rehydrate()
				owner := it.throwable.OwnerID
				source := projectileHurtSource(owner, clientsByID[owner], mobsByID[owner])
				if hurt := m.HurtByWaterSplash(it.throwable.X, it.throwable.Z, source); hurt.BodyHurt || hurt.Accepted {
					shl.waterHurts = append(shl.waterHurts, thrownMobHitOf(dim, it, m, rules.DamageTypeIndirectMagic, hurt.Softened, true))
				}
				if !m.Dead && m.OnFire() {
					m.SetMetadataFireTicks(0)
					shl.waterMobs = append(shl.waterMobs, waterDouse{w: it.w, kind: m.Type, x: m.X, y: m.Y, z: m.Z})
				}
				continue
			}
			if c := clientsByID[target.EntityID]; c != nil && !c.player.Vitals().Dead &&
				c.player.Vitals().FireTicks > 0 {
				shl.waterPlayers = append(shl.waterPlayers, c)
			}
		}
		return shl
	}
	brewed := rules.PotionInstances(contents)
	if len(brewed) == 0 {
		return shl
	}
	if it.throwable.Kind == entity.ThrownLingeringPotion {
		scale := float32(rules.LingeringDurationScale)
		if rawScale, ok := it.stack.PotionDurationScale(); ok {
			scale = rawScale
		} else if it.stack.Removes(protocol.DataComponentPotionDurationScale) {
			scale = 1
		}
		cloud := make([]effect.Instance, 0, len(brewed))
		for _, in := range brewed {
			cloud = append(cloud, rules.LingeringInstance(effect.Clone(in), float64(scale)))
		}
		shl.cloud = cloud
		shl.durationScale = scale
		return shl
	}
	durationScale := it.stack.PotionDurationScaleOf()
	deferred := s.plugins != nil && s.plugins.Has(pluginruntime.PotionSplash)
	shl.splash, shl.brewed, shl.durationScale = true, brewed, durationScale
	for _, hit := range it.throwable.SplashHits(it.throwable.X, it.throwable.Y, it.throwable.Z, targets) {
		landing := splashLanding(brewed, hit.Scale, durationScale)
		if len(landing) == 0 {
			continue
		}
		owner := it.throwable.OwnerID
		src := instantSource{ownerID: owner, ownerUUID: it.ownerUUID, ownerMob: mobsByID[owner] != nil, bodyID: it.throwable.ID, bodyName: "entity.minecraft.splash_potion",
			bodyX: it.throwable.X, bodyZ: it.throwable.Z}
		src.ownerIsPlayer, src.ownerCreative, src.thrown = shooterIsPlayer(owner, clientsByID), shooterCreative(owner, clientsByID), true
		if hit.Target.Type == protocol.EntityTypeMannequin {
			shl.mannequins = append(shl.mannequins, mannequinEffectTell{w: it.w, ent: mannequinsByID[hit.Target.EntityID], effects: landing, scale: hit.Scale, src: src})
			continue
		}
		if m := mobsByID[hit.Target.EntityID]; m != nil {
			if ent := dim.mobs.book[m]; deferred && ent != nil {
				shl.pending = append(shl.pending, pendingSplash{mob: m.ID, id: ent.uuid, scale: hit.Scale, src: src})
				continue
			}
			hits, changes := landMobEffects(dim, it.w, m, landing, hit.Scale, it.throwable.X, it.throwable.Z, src)
			shl.instantHurts = append(shl.instantHurts, hits...)
			if tell, ok := mobEffectTell(dim, m, changes); ok {
				shl.mobs = append(shl.mobs, tell)
			}
			continue
		}
		if c := clientsByID[hit.Target.EntityID]; c != nil && !c.player.Vitals().Dead {
			if deferred {
				shl.pending = append(shl.pending, pendingSplash{c: c, scale: hit.Scale, src: src})
				continue
			}
			shl.players = append(shl.players, splashPlayerTell{c: c, effects: landing, scale: hit.Scale, src: src})
		}
	}
	return shl
}

func splashLanding(brewed []effect.Instance, scale float64, durationScale float32) []effect.Instance {
	var landing []effect.Instance
	for _, in := range brewed {
		if registry.MobEffectOf(in.ID).Instant {
			landing = append(landing, in)
		} else if scaled, ok := rules.SplashInstance(in, scale, durationScale); ok {
			landing = append(landing, effect.Clone(scaled))
		}
	}
	return landing
}

func (s *Server) dowseWaterFire(w *world.World, bx, by, bz, face int32) {
	for _, cell := range rules.WaterDowseCells(bx, by, bz, face) {
		newState, event, candle, ok := rules.DowseFire(w.BlockAt(cell[0], cell[1], cell[2]))
		if !ok {
			continue
		}
		s.setBlockAndTell(w, cell[0], cell[1], cell[2], newState)
		if candle {
			s.broadcastSoundPacketExcept(w, nil, candleExtinguishSound(float64(cell[0]), float64(cell[1]), float64(cell[2])))
			s.gameEvent(w, rules.GameEventBlockChange, float64(cell[0])+0.5, float64(cell[1])+0.5, float64(cell[2])+0.5, rules.GameEventContext{})
		}
		if event != 0 {
			s.broadcastLevelEvent(w, event, cell[0], cell[1], cell[2], 0)
		}
	}
}

type thrownMobHit struct {
	damageType registry.DamageType
	w          *world.World
	victimID   int32
	kind       entity.MobType
	sound      protocol.SoundHolder
	volume     float32
	pitch      float32
	silent     bool
	causeID    int32
	directID   int32
	x, y, z    float64
	vx, vy, vz float64
	kb         *mobKnockback
	health     []byte

	watchers []uuid.UUID

	softened bool
}

func thrownSpawnPayload(it *thrownEntity) []byte {
	t := it.throwable
	return spawnEntityPayload(spawnEntity{
		id: t.ID, uuid: it.uuid, typ: t.Kind.EntityType(),
		x: t.X, y: t.Y, z: t.Z,
		vx: t.VX, vy: t.VY, vz: t.VZ,
		pitch: encodeAngle(t.Pitch),
		yaw:   encodeAngle(t.Yaw),
		data:  t.OwnerID,
	})
}

func thrownMetadataPayload(it *thrownEntity, full bool) []byte {
	var b protocol.Buffer
	b.PutVarInt(it.throwable.ID)
	if flags := it.look.flagsWithFire(it.toldFire); full || flags != 0 {
		b.PutMetadata(protocol.MetadataIndexEntityFlags, protocol.MetadataByte)
		b.PutU8(flags)
	}
	if full || it.throwable.Silent {
		b.PutMetadata(protocol.MetadataIndexSilent, protocol.MetadataBoolean)
		b.PutBool(it.throwable.Silent)
	}
	if full || it.throwable.NoGravity {
		b.PutMetadata(protocol.MetadataIndexNoGravity, protocol.MetadataBoolean)
		b.PutBool(it.throwable.NoGravity)
	}
	if full || it.throwable.TicksFrozen != 0 {
		b.PutMetadata(protocol.MetadataIndexTicksFrozen, protocol.MetadataVarInt)
		b.PutVarInt(int32(it.throwable.TicksFrozen))
	}
	if it.throwable.Kind == entity.ThrownWitherSkull {
		if full || it.throwable.Dangerous {
			b.PutMetadata(protocol.MetadataIndexItemSlot, protocol.MetadataBoolean)
			b.PutBool(it.throwable.Dangerous)
		}
	} else if !it.throwable.Kind.IsWindCharge() && it.throwable.Kind != entity.ThrownShulkerBullet &&
		it.throwable.Kind != entity.ThrownLlamaSpit && it.throwable.Kind != entity.ThrownDragonFireball {
		b.PutMetadata(protocol.MetadataIndexItemSlot, protocol.MetadataSlot)
		b.PutSlot(it.stack)
	}
	was := customName{}
	if full {
		was = customName{wire: "\x00", visible: !it.custom.visible}
	}
	it.custom.putMetadata(&b, was)
	b.EndMetadata()
	return b.Bytes()
}

func thrownFlagsPayload(it *thrownEntity) []byte {
	var b protocol.Buffer
	b.PutVarInt(it.throwable.ID)
	b.PutMetadata(protocol.MetadataIndexEntityFlags, protocol.MetadataByte)
	b.PutU8(it.look.flagsWithFire(it.toldFire))
	b.EndMetadata()
	return b.Bytes()
}

func thrownZeroDeltaPayload(it *thrownEntity) []byte {
	var b protocol.Buffer
	b.Grow(entityPositionRotLen)
	protocol.PutMoveEntityPos(&b, it.throwable.ID, 0, 0, 0, 0, false)
	return b.Bytes()
}

func thrownTeleportPayload(t *entity.Thrown) []byte {
	var b protocol.Buffer
	b.Grow(teleportEntityLen)
	protocol.PutEntityPositionSync(&b, t.ID, t.X, t.Y, t.Z, t.Yaw, t.Pitch, false)
	return b.Bytes()
}

func (s *Server) killThrown(it *thrownEntity) {
	s.arrowsMu.Lock()
	it.throwable.Dead = true
	held := it.held
	s.arrowsMu.Unlock()
	s.entityDestroyed(it.uuid)
	if !held {
		s.broadcastWorld(it.w, protocol.IDPlayRemoveEntities,
			removeEntitiesPayload([]int32{it.throwable.ID}))
	}
}

func (s *Server) teleportThrown(it *thrownEntity, to player.Position, by string) {
	thrownTracker.teleport(s, it, func() {
		it.throwable.SetPos(to.X, to.Y, to.Z)
		it.throwable.VX, it.throwable.VY, it.throwable.VZ = 0, 0, 0
	})
	logTeleported("thrown body", to, by)
}

func (s *Server) thrownTwinAt(it *thrownEntity, to *dimension, pos player.Position) *thrownEntity {
	t := it.throwable
	twin := s.thrownOfTag(to.w, t.Kind, registry.EntityTypes[t.Kind.EntityType()], thrownTag(it).Entries())
	if twin == nil {
		return nil
	}
	tt := twin.throwable
	tt.SetPos(pos.X, pos.Y, pos.Z)
	tt.Yaw, tt.Pitch = t.Yaw, t.Pitch
	tt.TickCount = t.TickCount
	tt.Rand, tt.RandSrc = t.Rand, t.RandSrc
	twin.variant = it.variant
	twin.targetUUID = it.targetUUID
	return twin
}

func (s *Server) portalTwinOfThrown(it *thrownEntity, to *dimension, arrival world.SpawnPos, kind rules.PortalKind, exitAxis [2]int32) *thrownEntity {
	twin := s.thrownTwinAt(it, to, player.Position{
		X: float64(arrival.X) + 0.5,
		Y: float64(arrival.Y),
		Z: float64(arrival.Z) + 0.5,
	})
	if twin == nil {
		return nil
	}
	twin.portal = rules.EntityPortal{Cooldown: projectileCooldownTicks}
	if turn := portalTurnAt(it.w, kind, player.Position{X: it.throwable.X, Y: it.throwable.Y, Z: it.throwable.Z, Yaw: twin.throwable.Yaw}, exitAxis); turn != 0 {
		twin.throwable.Yaw += turn
	}
	return twin
}

func (s *Server) finishThrownTravel(it *thrownEntity, kind rules.PortalKind) {
	from := s.dimensionOfWorld(it.w)
	pos := player.Position{X: it.throwable.X, Y: it.throwable.Y, Z: it.throwable.Z}
	if kind == rules.PortalEnd && from.w.DimensionTypeName() == world.EndType && it.throwable.Kind == entity.ThrownEnderPearl {
		if owner := s.clientByUUID(it.ownerUUID); owner != nil && !owner.player.SeenCredits() {
			s.arrowsMu.Lock()
			s.thrown = append(s.thrown, it)
			thrownTracker.file(s, it)
			s.arrowsMu.Unlock()
			return
		}
	}
	s.crossPortal(it.w, it.throwable.ID, pos, kind, func(to *dimension, spot world.SpawnPos, exitAxis [2]int32) func() {
		twin := s.portalTwinOfThrown(it, to, spot, kind, exitAxis)
		if twin == nil {
			return nil
		}
		return func() {
			twin.throwable.OwnerID = s.resolveOwner(twin.ownerUUID)
			s.registerThrown(twin)
			slog.Debug("thrown body travelled through a portal", "to", to.name, "x", twin.throwable.X, "y", twin.throwable.Y, "z", twin.throwable.Z)
		}
	}, func() {
		s.arrowsMu.Lock()
		defer s.arrowsMu.Unlock()
		s.thrown = append(s.thrown, it)
		thrownTracker.file(s, it)
	})
}

func (t *mobDimTick) witchThrewPotion(fx *mobEffects, ev entity.MobEvent) {
	h, w := t.h, t.w
	fx.potions = append(fx.potions, mobPotionThrow{
		w: w, thrower: ev.Mob.ID, potion: ev.Potion,
		x: ev.X, y: ev.Y, z: ev.Z, vx: ev.VX, vy: ev.VY, vz: ev.VZ,
	})
	if ent, ok := h.book[ev.Mob]; ok {
		fx.potions[len(fx.potions)-1].throwerUUID = ent.uuid
	}
	fx.voiceID(w, ev.Mob, registry.SoundEntityWitchThrow, 1, ev.Pitch)
}
