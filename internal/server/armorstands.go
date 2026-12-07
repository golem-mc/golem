package server

import (
	"context"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/plugin"
	"log/slog"
	"math"
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type armorStandEntity struct {
	stand *entity.ArmorStand
	w     *world.World
	uuid  uuid.UUID
	bodySeat
	bodyTrack[*armorStandMeta]
	metaSeen *armorStandMeta
	portal   rules.EntityPortal

	tags nbt.StringSet

	custom customName
	look   entityLook

	locator locatorBar

	onFire      bool
	spawnReason uint8 // plugin.SpawnReason+1; 0 means SpawnDefault

	// Immutable metadata snapshots are shared by watchers under the stands lock.
	metadata *armorStandMeta
}

var standTracker = trackedKind[*armorStandEntity, *armorStandMeta]{
	twinAt:           posTwin((*Server).armorStandTwinAt),
	before:           func(s *Server, ent *armorStandEntity) { s.stopSeatRiding(ent) },
	setDead:          func(ent *armorStandEntity) { ent.stand.Dead = true },
	hasDead:          func(s *Server) *bool { return &s.standHasDead },
	unlistOnKill:     true,
	portal:           func(it *armorStandEntity) *rules.EntityPortal { return &it.portal },
	gatewaySet:       func(_ *Server, it *armorStandEntity, to player.Position) { it.stand.SetPos(to.X, to.Y, to.Z) },
	trackWorldChunks: true,
	admitsType:       func(typ string) bool { return typ == armorStandEntityID },
	steppedPath:      true,
	invalidatePiston: func(dim *dimension) { dim.pistons.armorStands.built = false },
	pistonBit:        pistonArmorStands,

	rangeChunks: registry.EntityTypeArmorStand.Size().TrackingRange,
	lock:        func(s *Server) *sync.Mutex { return &s.armorStandsMu },
	list:        func(s *Server) *[]*armorStandEntity { return &s.armorStands },
	chunks:      func(s *Server) *entity.ChunkIndex[*armorStandEntity] { return &s.standChunks },
	filing:      func(it *armorStandEntity) *entity.Filing { return &it.stand.Filing },
	uuid:        func(it *armorStandEntity) uuid.UUID { return it.uuid },
	track:       func(ent *armorStandEntity) *bodyTrack[*armorStandMeta] { return &ent.bodyTrack },
	world:       func(ent *armorStandEntity) *world.World { return ent.w },
	id:          func(ent *armorStandEntity) int32 { return ent.stand.ID },
	dead:        func(ent *armorStandEntity) bool { return ent.stand.Dead },
	crossed: func(_ *Server, it *armorStandEntity, _ player.Position) {
		it.stand.VX, it.stand.VY, it.stand.VZ = 0, 0, 0
	},
	box: func(ent *armorStandEntity) [6]float64 { return corners(ent.stand.BlastBox()) },
	pose: func(ent *armorStandEntity) bodyPose {
		st := ent.stand
		return bodyPose{x: st.X, y: st.Y, z: st.Z, yaw: st.Yaw, pitch: ent.look.pitch, onGround: st.OnGround}
	},
	pairing: armorStandPairing,
	own:     armorStandMetaOf,
}

func (s *Server) newArmorStandEntity(w *world.World, x, y, z float64) *armorStandEntity {
	return &armorStandEntity{
		stand: entity.NewArmorStand(s.nextEntity(), x, y, z),
		w:     w,
		uuid:  uuid.New(),
	}
}

// Read before taking projectile locks.
func (s *Server) armorStandSnapshots(reach *thrownReach) map[*world.World][]entity.ArrowTarget {
	s.armorStandsMu.Lock()
	defer s.armorStandsMu.Unlock()
	if len(s.armorStands) == 0 {
		return nil
	}
	byWorld := make(map[*world.World][]entity.ArrowTarget)
	for ent := range reachedBodies(reach, s.armorStands, &s.standChunks, func(e *armorStandEntity) *world.World { return e.w }) {
		if ent.stand.Dead || ent.stand.Marker {
			continue
		}
		minX, minY, minZ, maxX, maxY, maxZ := ent.stand.BlastBox()
		byWorld[ent.w] = append(byWorld[ent.w], entity.ArrowTarget{
			EntityID: ent.stand.ID,
			Type:     protocol.EntityTypeArmorStand,
			MinX:     minX, MinY: minY, MinZ: minZ,
			MaxX: maxX, MaxY: maxY, MaxZ: maxZ,
		})
	}
	for _, ts := range byWorld {
		sortReached(reach, ts)
	}
	return byWorld
}

const goatSensorReach = 16.7

// Read before taking the mob lock and preserve list order for target ties.
func (s *Server) armorStandRamTargets() map[*world.World][]entity.StandTarget {
	var goatAreas map[*world.World][][2]float64
	s.lockTick(&s.mobsMu)
	for _, dim := range s.allDims() {
		if dim.mobs.goats == 0 {
			continue
		}
		if goatAreas == nil {
			goatAreas = make(map[*world.World][][2]float64)
		}
		var areas [][2]float64
		for _, m := range dim.mobs.herd {
			if m.Type != entity.TypeGoat {
				continue
			}
			areas = append(areas, [2]float64{m.X, m.Z})
		}
		goatAreas[dim.w] = areas
	}
	s.unlockTick(&s.mobsMu)
	if goatAreas == nil {
		return nil
	}
	s.armorStandsMu.Lock()
	defer s.armorStandsMu.Unlock()
	ents := make([]*armorStandEntity, 0, 512)
	keys := make([]uint64, 0, 512)
	var (
		w *world.World
		g [2]float64
	)
	visit := func(ent *armorStandEntity) bool {
		st := ent.stand
		if math.Abs(st.X-g[0]) <= goatSensorReach && math.Abs(st.Z-g[1]) <= goatSensorReach &&
			ent.w == w && !st.Dead && !st.Marker && !st.Invisible && !st.Invulnerable {
			keys = append(keys, uint64(uint32(st.ID))<<32|uint64(len(ents)))
			ents = append(ents, ent)
		}
		return true
	}
	for w = range goatAreas {
		for _, g = range goatAreas[w] {
			area := chunkArea{
				world.ChunkOf(g[0] - goatSensorReach), world.ChunkOf(g[1] - goatSensorReach),
				world.ChunkOf(g[0] + goatSensorReach), world.ChunkOf(g[1] + goatSensorReach),
			}
			for z := area.minZ; z <= area.maxZ; z++ {
				for x := area.minX; x <= area.maxX; x++ {
					s.standChunks.Visit(world.ChunkPos{X: x, Z: z}, visit)
				}
			}
		}
	}
	if len(ents) == 0 {
		return nil
	}
	slices.Sort(keys)
	byWorld := make(map[*world.World][]entity.StandTarget)
	var (
		cur     *world.World
		targets []entity.StandTarget
	)
	for i, k := range keys {
		if i > 0 && k>>32 == keys[i-1]>>32 {
			continue
		}
		ent := ents[uint32(k)]
		if ent.w != cur {
			if cur != nil {
				byWorld[cur] = targets
			}
			cur, targets = ent.w, byWorld[ent.w]
			if targets == nil {
				targets = make([]entity.StandTarget, 0, len(keys))
			}
		}
		st := ent.stand
		minX, minY, _, maxX, maxY, _ := st.BlastBox()
		_, ey, _ := st.EyePosition()
		targets = append(targets, entity.StandTarget{
			ID: st.ID, X: st.X, Y: st.Y, Z: st.Z,
			W: maxX - minX, H: maxY - minY, Eye: ey - st.Y,
		})
	}
	byWorld[cur] = targets
	return byWorld
}

type standRam struct {
	w    *world.World
	id   int32
	yaw  float64
	push float64
}

func (s *Server) ramStand(r standRam) {
	s.armorStandsMu.Lock()
	defer s.armorStandsMu.Unlock()
	if ent := standTracker.byIDLocked(s, r.w, r.id); ent != nil && !ent.stand.Dead {
		ent.stand.KnockbackAlong(r.yaw, r.push, standKnockbackScale(ent.stand))
	}
}

const (
	soundArmorStandPlace = registry.SoundEntityArmorStandPlace
	soundArmorStandBreak = registry.SoundEntityArmorStandBreak
)

func armorStandPairing(ent *armorStandEntity) []outbound {
	packets := []outbound{
		{id: protocol.IDPlaySpawnEntity, data: spawnArmorStandPayload(ent)},
		{id: protocol.IDPlayEntityMetadata, data: armorStandMetadataPayload(ent, false)},
	}
	if attrs := ent.stand.Attributes().Syncable(); len(attrs) != 0 {
		packets = append(packets, outbound{id: protocol.IDPlayUpdateAttributes, data: attributesPayload(ent.stand.ID, attrs)})
	}
	packets = append(packets, outbound{id: protocol.IDPlayEntityEquipment, data: armorStandEquipment(ent)})
	return bundle(ent.seatPairing(pairing(packets...)))
}

func spawnArmorStandPayload(ent *armorStandEntity) []byte {
	s := ent.stand
	return spawnEntityPayload(spawnEntity{
		id: s.ID, uuid: ent.uuid, typ: protocol.EntityTypeArmorStand,
		x: s.X, y: s.Y, z: s.Z,
		pitch:   encodeAngle(ent.look.pitch),
		yaw:     encodeAngle(s.Yaw),
		headYaw: encodeAngle(s.Yaw),
	})
}

var armorStandPoseIndices = [][2]uint8{
	{protocol.MetadataIndexArmorStandHead, 0},
	{protocol.MetadataIndexArmorStandBody, 1},
	{protocol.MetadataIndexArmorStandLeftArm, 2},
	{protocol.MetadataIndexArmorStandRightArm, 3},
	{protocol.MetadataIndexArmorStandLeftLeg, 4},
	{protocol.MetadataIndexArmorStandRightLeg, 5},
}

var armorStandPoseParts = [...]string{"Head", "Body", "LeftArm", "RightArm", "LeftLeg", "RightLeg"}

func armorStandFlags(s *entity.ArmorStand) uint8 {
	var flags uint8
	if s.Small {
		flags |= protocol.ArmorStandFlagSmall
	}
	if s.ShowArms {
		flags |= protocol.ArmorStandFlagArms
	}
	if s.NoBasePlate {
		flags |= protocol.ArmorStandFlagNoBasePlate
	}
	if s.Marker {
		flags |= protocol.ArmorStandFlagMarker
	}
	return flags
}

func armorStandEquipment(ent *armorStandEntity) []byte {
	s := ent.stand
	stacks := [6]protocol.ItemStack{
		s.MainHand, s.OffHand,
		s.Worn[0], s.Worn[1], s.Worn[2], s.Worn[3],
	}
	var b protocol.Buffer
	b.PutVarInt(s.ID)
	for i := range stacks {
		entry := uint8(i)
		if i < len(stacks)-1 {
			entry |= 0x80
		}
		b.PutU8(entry)
		b.PutSlot(stacks[i])
	}
	return b.Bytes()
}

func (c *client) armorStandWithinReach(ent *armorStandEntity, attack bool) bool {
	minX, minY, minZ, maxX, maxY, maxZ := ent.stand.BlastBox()
	if attack {
		return c.withinAttackRange(minX, minY, minZ, maxX, maxY, maxZ)
	}
	pos := c.player.Position()
	return rules.WithinEntityInteractionRange(c.entityRange(), pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z,
		minX, minY, minZ, maxX, maxY, maxZ)
}

func (c *client) placeArmorStand(hand, x, y, z, face int32) (handled bool, err error) {
	c.useSwing = swingNone
	stack := c.heldItem(hand)
	if registry.Item(stack.ItemID) != registry.ItemArmorStand {
		return false, nil
	}
	if face == protocol.FaceBottom {
		return true, nil
	}
	w := c.theWorld()
	ctx := rules.PlacementContext{Face: face, ReplacingClickedOn: true, CursorX: 0.5, CursorY: 0.5, CursorZ: 0.5}
	nx, ny, nz := x, y, z
	if !rules.CanBeReplaced(w.BlockAt(x, y, z), registry.Block(registry.BlockCount), ctx) {
		off := protocol.FaceOffset[face]
		nx, ny, nz = x+off[0], y+off[1], z+off[2]
		if !rules.CanBeReplaced(w.BlockAt(nx, ny, nz), registry.Block(registry.BlockCount), rules.PlacementContext{Face: face}) {
			return true, nil
		}
	}
	box := entity.ArmorStandPlacementBox(nx, ny, nz)
	if w.BoxCollides(box.Corners()) || c.srv.boxTaken(w, box) {
		return true, nil
	}
	spawnY := float64(ny) + w.SpawnYOffset(nx, ny, nz, true, entity.ArmorStandWidth/2)
	ent := c.srv.newArmorStandEntity(w, float64(nx)+0.5, spawnY, float64(nz)+0.5)
	ent.stand.Yaw = entity.ArmorStandPlacementYaw(c.player.Position().Yaw)
	c.srv.applyArmorStandItemData(ent, stack)
	c.useSwing = swingPredicted
	standTracker.register(c.srv, ent)
	if !c.srv.bodySpawned(ent.uuid, plugin.SpawnDefault) {
		return true, nil
	}
	c.gameEventAt(rules.GameEventEntityPlace, ent.stand.X, ent.stand.Y, ent.stand.Z, 0)
	c.srv.broadcastSoundID(w, soundArmorStandPlace, protocol.SoundCategoryBlock,
		ent.stand.X, ent.stand.Y, ent.stand.Z, 0.75, 0.8)
	c.awardUsedHeld(hand)
	if c.player.GameMode() != protocol.GameModeCreative {
		if err := c.consumeHeld(hand); err != nil {
			return true, err
		}
	}
	return true, nil
}

func (s *Server) boxTaken(w *world.World, box entity.AABB) bool {
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	for _, c := range clients {
		if c.theWorld() != w || c.player.GameMode() == protocol.GameModeSpectator {
			continue
		}
		pos := c.player.Position()
		d := c.dims(c.player.Appearance().Pose)
		if box.Crosses(entity.NewAABB(pos.X-d.Width/2, pos.Y, pos.Z-d.Width/2,
			pos.X+d.Width/2, pos.Y+d.Height, pos.Z+d.Width/2)) {
			return true
		}
	}

	s.mobsMu.Lock()
	for _, m := range s.herdOf(w).herd {
		if box.Crosses(entity.NewAABB(m.BlastBox())) {
			s.mobsMu.Unlock()
			return true
		}
	}
	s.mobsMu.Unlock()

	return kindTaken(s, &standTracker, w, box) || kindTaken(s, &endCrystalTracker, w, box) ||
		kindTaken(s, &itemTracker, w, box) || kindTaken(s, &orbTracker, w, box) ||
		kindTaken(s, &tntTracker, w, box) || kindTaken(s, &fallingTracker, w, box) ||
		kindTaken(s, &boatTracker, w, box) || kindTaken(s, &minecartTracker, w, box) ||
		kindTaken(s, &cloudTracker, w, box) || kindTaken(s, &arrowTracker, w, box) ||
		kindTaken(s, &mannequinTracker, w, box) || s.fixtureBoxTaken(w, box) ||
		kindTaken(s, &paintingTracker, w, box) || kindTaken(s, &knotTracker, w, box) ||
		kindTaken(s, &eyeTracker, w, box) || kindTaken(s, &fangsTracker, w, box) ||
		kindTaken(s, &fireworkTracker, w, box) || kindTaken(s, &thrownTracker, w, box) ||
		kindTaken(s, &bobberTracker, w, box) || kindTaken(s, &boltTracker, w, box) ||
		s.frameBoxTaken(w, box)
}

func (s *Server) fixtureBoxTaken(w *world.World, box entity.AABB) bool {
	s.fixturesMu.Lock()
	defer s.fixturesMu.Unlock()
	for _, ent := range s.fixtures {
		if ent.w == w && !ent.dead {
			c := fixtureBoxOf(ent)
			if box.CrossesBounds(c[0], c[1], c[2], c[3], c[4], c[5]) {
				return true
			}
		}
	}
	return false
}

func kindTaken[B, S any](s *Server, k *trackedKind[B, S], w *world.World, box entity.AABB) bool {
	taken := false
	eachLive(s, k, w, func(it B) {
		c := k.box(it)
		taken = taken || box.CrossesBounds(c[0], c[1], c[2], c[3], c[4], c[5])
	})
	return taken
}

func (s *Server) applyArmorStandItemData(ent *armorStandEntity, stack protocol.ItemStack) {
	ent.custom, ent.look.customData = customNameOfStack(stack), stack.CustomData()
	if compound := itemEntityData(stack, protocol.EntityTypeArmorStand); compound != nil {
		custom := customNameOfTag(compound)
		if _, named := compound["CustomName"]; !named {
			custom.wire = ent.custom.wire
		}
		ent.custom = custom
		applyArmorStandFields(ent, compound)
	}
}

func (c *client) attackArmorStand(target int32) bool {
	s := c.srv
	s.armorStandsMu.Lock()
	ent := standTracker.byIDLocked(s, c.theWorld(), target)
	if ent == nil {
		s.armorStandsMu.Unlock()
		return false
	}
	mode := c.player.GameMode()
	if ent.stand.IgnoresPunch(mode == protocol.GameModeAdventure) || !c.armorStandWithinReach(ent, true) {
		s.armorStandsMu.Unlock()
		return true
	}
	if !c.mayInteractAt(int32(math.Floor(ent.stand.X)), int32(math.Floor(ent.stand.Z))) {
		s.armorStandsMu.Unlock()
		return true
	}
	creative := mode == protocol.GameModeCreative
	held := c.heldItem(protocol.HandMain)
	if s.entityDamageListened() {
		id := ent.uuid
		s.armorStandsMu.Unlock()
		_, ok := s.askNonlivingDamage(c.theWorld(), id, meleeDamageType(held), &damageCause{entityID: c.player.EntityID}, 1)
		s.armorStandsMu.Lock()
		if !ok || standTracker.byIDLocked(s, c.theWorld(), target) != ent {
			s.armorStandsMu.Unlock()
			return true
		}
	}
	outcome := ent.stand.Punch(int64(s.ticksRun.Load()), creative)
	victim := smashVictim{id: ent.stand.ID, x: ent.stand.X, y: ent.stand.Y, z: ent.stand.Z,
		onGround: ent.stand.OnGround, loot: snapshotLoot(s.snapshotOf(&armorStandEntityOps, ent, nil))}
	bx0, by0, bz0, bx1, by1, bz1 := ent.stand.BlastBox()
	victim.halfWidth = (bx1 - bx0) / 2
	var shake []byte
	switch outcome {
	case entity.PunchBroke:
		standTracker.removeLocked(s, ent)
	case entity.PunchShaken:
		shake = entityEventPayload(ent.stand.ID, protocol.EntityStatusArmorStandShake)
	}
	s.armorStandsMu.Unlock()
	if outcome == entity.PunchRefused {
		c.attackSound(soundAttackNoDamage)
		return true
	}
	c.standBlowFeedback(ent, held, victim.loot, bx0, by0, bz0, bx1, by1, bz1)
	if outcome == entity.PunchBroke {
		brk := armorStandBreak{particles: true}
		if !creative {
			brk.item, brk.equipment = true, true
		}
		s.breakArmorStandTail(ent, brk)
		c.smashStand(victim)
		c.standBlowCosts(held)
		return true
	}
	if shake != nil {
		s.broadcastWorld(c.theWorld(), protocol.IDPlayEntityEvent, shake)
		s.gameEvent(c.theWorld(), rules.GameEventEntityDamage, victim.x, victim.y, victim.z, c.gameEventContext(0))
	}
	c.smashStand(victim)
	c.standBlowCosts(held)
	return true
}

func (c *client) standBlowFeedback(ent *armorStandEntity, held protocol.ItemStack, loot func() *rules.LootEntity, minX, minY, minZ, maxX, maxY, maxZ float64) {
	strength := rules.AttackStrengthScale(int(c.attackStrengthTicks.Load()), c.attackSpeed())
	ctx := c.attackEnchContext(meleeDamageType(held), protocol.EntityTypeArmorStand, loot)
	attackDamage := c.attackDamage()
	plain := rules.AttackDamage(attackDamage, false, 1)
	magic := (rules.EnchantedDamage(held, &ctx, plain) - plain) * strength
	fx := c.blowFeedback(held, strength, c.canCriticalAttack(true), magic)
	knockback := rules.AttackKnockback(rules.EnchantedKnockback(held, &ctx, c.attackKnockbackBase()), fx.Knockback)
	if knockback > 0 {
		yaw := float64(c.player.Position().Yaw)
		c.srv.armorStandsMu.Lock()
		if !ent.stand.Dead {
			ent.stand.KnockbackAlong(yaw, knockback, standKnockbackScale(ent.stand))
		}
		c.srv.armorStandsMu.Unlock()
	}
	c.endSprintAfterKnockback(knockback)
	standID := ent.stand.ID
	if fx.Sweep {
		c.sweepHurt(c.theWorld(), held, attackDamage, standID, minX, minY, minZ, maxX, maxY, maxZ, strength)
	}
	c.landedBlowFeedback(fx, standID)
}

func (c *client) standBlowCosts(held protocol.ItemStack) {
	c.awardWeaponHit(held)
	c.wearHeld(protocol.HandMain, registry.StackDamagePerAttack(held))
	c.exhaust(rules.AttackExhaustion)
}

func (c *client) sweepStands(yaw float64, reaches func(ent *armorStandEntity) bool) {
	s := c.srv
	w := c.theWorld()
	mode := c.player.GameMode()
	creative := mode == protocol.GameModeCreative
	now := int64(s.ticksRun.Load())
	var broke []*armorStandEntity
	var shaken []int32
	var shakenAt [][3]float64
	s.armorStandsMu.Lock()
	for _, ent := range slices.Clone(s.armorStands) {
		if ent.w != w || ent.stand.Dead || ent.stand.IgnoresPunch(mode == protocol.GameModeAdventure) || !reaches(ent) {
			continue
		}
		switch ent.stand.Punch(now, creative) {
		case entity.PunchBroke:
			standTracker.removeLocked(s, ent)
			broke = append(broke, ent)
		case entity.PunchShaken:
			shaken = append(shaken, ent.stand.ID)
			shakenAt = append(shakenAt, [3]float64{ent.stand.X, ent.stand.Y, ent.stand.Z})
			ent.stand.KnockbackAlong(yaw, rules.SweepShove, standKnockbackScale(ent.stand))
		}
	}
	s.armorStandsMu.Unlock()
	for _, ent := range broke {
		s.breakArmorStandTail(ent, armorStandBreak{particles: true, item: !creative, equipment: !creative})
	}
	for i, id := range shaken {
		s.broadcastWorld(w, protocol.IDPlayEntityEvent, entityEventPayload(id, protocol.EntityStatusArmorStandShake))
		s.gameEvent(w, rules.GameEventEntityDamage, shakenAt[i][0], shakenAt[i][1], shakenAt[i][2], c.gameEventContext(0))
	}
}

func (c *client) smashStand(v smashVictim) {
	held := c.heldItem(protocol.HandMain)
	fall, smash := c.smashFall(held)
	if smash {
		c.landSmash(c.theWorld(), fall, v)
	}
	c.finishMeleeItemEffects(held, c.attackEnchContext(meleeDamageType(held), protocol.EntityTypeArmorStand, v.loot), fall, smash)
}

func (c *client) useOnArmorStand(target int32, hand int32, ox, oy, oz float64) (handled bool, err error) {
	s := c.srv
	asked := false
again:
	s.armorStandsMu.Lock()
	ent := standTracker.byIDLocked(s, c.theWorld(), target)
	if ent == nil {
		s.armorStandsMu.Unlock()
		return false, nil
	}
	if !c.armorStandWithinReach(ent, false) {
		s.armorStandsMu.Unlock()
		return true, nil
	}
	held := c.heldItem(hand)
	slot, use := ent.stand.UseSlot(held, ox, oy, oz)
	if use != entity.StandUseSwap {
		s.armorStandsMu.Unlock()
		return use == entity.StandUseRefused, nil
	}
	before := ent.stand.StackOf(slot)
	if !asked && c.pluginListening(pluginruntime.PlayerArmorStandManipulate) {
		// Listeners run with no lock held, so the use is read again after.
		asked = true
		uid := ent.uuid
		s.armorStandsMu.Unlock()
		if !c.pluginStandManipulate(uid, slot, held, before) {
			return true, nil
		}
		goto again
	}
	handStack, swapped := ent.stand.SwapItem(slot, held, c.player.GameMode() == protocol.GameModeCreative)
	if !swapped {
		s.armorStandsMu.Unlock()
		return false, nil
	}
	equipment := armorStandEquipment(ent)
	after := ent.stand.StackOf(slot)
	fx := equipFx{x: ent.stand.X, y: ent.stand.Y, z: ent.stand.Z, category: protocol.SoundCategoryNeutral,
		silent: ent.look.silent}
	s.armorStandsMu.Unlock()

	c.replaceHeldWith(hand, handStack)
	s.broadcastWorld(c.theWorld(), protocol.IDPlayEntityEquipment, equipment)
	s.slotEquipFeedback(c.theWorld(), slot, before, after, fx)
	c.useSwing = swingServer
	return true, nil
}

type armorStandBreak struct {
	item bool

	equipment bool
	particles bool

	removed bool
}

func (s *Server) breakArmorStandTail(ent *armorStandEntity, brk armorStandBreak) {
	s.stopSeatRiding(ent)
	s.nonLivingDied(ent.w, ent.stand.X, ent.stand.Y, ent.stand.Z, rules.GameEventContext{})
	defer s.fireBodyEffects(ent.w, ent.stand.AllEffects(), ent.stand.ID, ent.stand.X, ent.stand.Y, ent.stand.Z, ent.stand.BlastBox)
	if !brk.removed {
		s.broadcastWorld(ent.w, protocol.IDPlayRemoveEntities,
			removeEntitiesPayload([]int32{ent.stand.ID}))
	}
	s.broadcastSoundID(ent.w, soundArmorStandBreak, protocol.SoundCategoryNeutral,
		ent.stand.X, ent.stand.Y, ent.stand.Z, 1.0, 1.0)
	if brk.particles {
		s.armorStandBreakingParticles(ent)
	}
	if !ent.w.BoolRule(world.RuleBlockDrops) {
		return
	}
	x, y, z := int32(math.Floor(ent.stand.X)), int32(math.Floor(ent.stand.Y)), int32(math.Floor(ent.stand.Z))
	if brk.item {
		if id, ok := entity.ArmorStandItem(); ok {
			stack := protocol.ItemStack{ItemID: id, Count: 1, CustomName: customNameText(ent.custom.tag())}
			s.spawnBlockDrop(ent.w, x, y, z, stack)
		}
	}
	if brk.equipment {
		for _, stack := range ent.stand.EquipmentDrops() {
			s.spawnBlockDrop(ent.w, x, y+1, z, stack)
		}
	}
}

type arrowStandHit struct {
	hitSound   registry.Sound
	w          *world.World
	standID    int32
	arrow      *arrowEntity
	damageType registry.DamageType
	dropless   bool
	mob        bool
	noBuild    bool
}

func (s *Server) arrowHitArmorStand(hit arrowStandHit) (landed, refused bool) {
	s.armorStandsMu.Lock()
	ent := standTracker.byIDLocked(s, hit.w, hit.standID)
	if ent == nil {
		s.armorStandsMu.Unlock()
		return false, false
	}
	damageType := hit.damageType
	switch {
	case damageType != 0:
	case hit.arrow != nil && hit.arrow.arrow.Trident:
		damageType = rules.DamageTypeTrident
	default:
		damageType = rules.DamageTypeArrow
	}
	griefingOff := hit.mob && !hit.w.BoolRule(world.RuleMobGriefing)
	if ent.stand.RefusesProjectile(damageType, hit.dropless, hit.noBuild, griefingOff) {
		s.armorStandsMu.Unlock()
		return false, true
	}
	if s.entityDamageListened() {
		id := ent.uuid
		s.armorStandsMu.Unlock()
		cause := &damageCause{}
		if hit.arrow != nil {
			cause.entityID = hit.arrow.arrow.OwnerID
		}
		_, ok := s.askNonlivingDamage(hit.w, id, damageType, cause, 1)
		s.armorStandsMu.Lock()
		if !ok {
			s.armorStandsMu.Unlock()
			return false, true
		}
		if standTracker.byIDLocked(s, hit.w, hit.standID) != ent {
			s.armorStandsMu.Unlock()
			return false, false
		}
	}
	standTracker.removeLocked(s, ent)
	s.armorStandsMu.Unlock()
	brk := armorStandBreak{particles: true}
	if !hit.dropless {
		brk.item, brk.equipment = true, true
	}
	s.breakArmorStandTail(ent, brk)
	return true, false
}

func (s *Server) armorStandBreakingParticles(ent *armorStandEntity) {
	x, y, z, dx, dy, dz := ent.stand.BreakingParticles()
	s.sendBlockParticles(ent.w, protocol.ParticleBlock, registry.BlockOakPlanks.DefaultState(), x, y, z, dx, dy, dz, 0.05, 10)
}

type standSends struct {
	trackSends
	told   []outbound
	toldTo []showTo
}

func (o *standSends) send() {
	o.trackSends.send()
	sendShows(o.told, o.toldTo)
}

func trackStand(ent *armorStandEntity, watchers []trackingWatcher, near *nearbyPlayers, tick uint64, out *standSends) {
	body := standTracker.body(ent)
	now := armorStandMetaOf(ent)
	metaChanged := ent.metaSeen != now
	if ent.metaSeen != nil && metaChanged {
		ent.needsSync = true
	}
	ent.metaSeen = now
	mt := ent.ride(body.t.stepDue(registry.EntityTypeArmorStand.Size().UpdateInterval, ent.takeSync()), ent.riding())
	var attributes []byte
	if dirty := ent.stand.Attributes().TakeDirty(); len(dirty) != 0 {
		attributes = attributesPayload(body.id, dirty)
	}
	still, prevTick := body.stillSince(tick)
	listed := body.watchers(near)
	if still && !metaChanged && !mt.gate && attributes == nil && !watchersChanged(watchers, listed, prevTick) {
		return
	}
	for _, i := range listed {
		wh := watchers[i]
		if wh.c.theWorld() != ent.w {
			continue
		}
		told, shown := ent.tracked.get(wh.c)
		seen := shown
		if !unchanged(still, wh.changedAt, prevTick) {
			told, seen = body.settle(wh.c, wh.x, wh.z, wh.chunkRadius, &out.trackSends)
		}
		if seen && shown {
			if mt.gate {
				standMove(&body, told, wh.c, mt, out)
			}
			if now != told.own {
				data := armorStandMetadataTable(body.id, now, told.own, armorStandMetaTick)
				out.told = append(out.told, outbound{id: protocol.IDPlayEntityMetadata, data: data})
				out.toldTo = append(out.toldTo, showTo{wh.c, body.w})
				told.own = now
			}
			if attributes != nil {
				out.told = append(out.told, outbound{id: protocol.IDPlayUpdateAttributes, data: attributes})
				out.toldTo = append(out.toldTo, showTo{wh.c, body.w})
			}
		}
	}
}

func watchersChanged(watchers []trackingWatcher, listed []int, prevTick uint64) bool {
	for _, i := range listed {
		if !unchanged(true, watchers[i].changedAt, prevTick) {
			return true
		}
	}
	return false
}

func standMove(v *trackedBody[*armorStandEntity, *armorStandMeta], told *toldBody[*armorStandMeta], c *client, mt moveTick, out *standSends) {
	mt.forced = false
	if packet, ok := v.movePacket(told, mt); ok {
		out.told = append(out.told, packet)
		out.toldTo = append(out.toldTo, showTo{c, v.w})
	}
}

func (s *Server) tickArmorStandTracking(watchers []trackingWatcher) {
	near := nearbyTracking(watchers)
	defer near.release()
	var out standSends
	s.lockTick(&s.armorStandsMu)
	for _, ent := range s.armorStands {
		if !ent.stand.Dead {
			trackStand(ent, watchers, near, s.trackingTick(), &out)
		}
	}
	s.unlockTick(&s.armorStandsMu)
	out.send()
}

func (s *Server) tickArmorStands() {
	s.lockTick(&s.armorStandsMu)
	none := len(s.armorStands) == 0
	s.unlockTick(&s.armorStandsMu)
	if none {
		return
	}
	gate := s.newEntityGate()
	watchers := s.trackingWatchers()
	near := nearbyTracking(watchers)
	defer near.release()

	var (
		broken []tornStand
		voided []tornStand
		out    standSends
		gates  []gatewayTouch

		travels []armorStandPortalTravel
	)
	var located []standLocated
	var cauldrons, snows []cellSpot
	var bodyLandings []bodyLanding
	var groundSteps []groundStep
	var eggs []mobTrample
	var slides []honeySlide

	colliders := s.collidersByWorld(armorStandCollisions, moversOf(s, &s.armorStandsMu, &s.armorStands, func(it *armorStandEntity) (*world.World, float64, float64) { return it.w, it.stand.X, it.stand.Z }))
	s.lockTick(&s.armorStandsMu)
	alive := s.armorStands[:0]
	for _, ent := range s.armorStands {
		if ent.stand.Dead {
			standTracker.unfile(ent)
			continue // a punch or a blast took it out; its tail ran there
		}
		trackStand(ent, watchers, near, s.trackingTick(), &out)
		riding := ent.riding()
		if !riding && !gate.ticksLoaded(ent.w, ent.stand.X, ent.stand.Z) {
			alive = append(alive, ent)
			continue
		}
		state := airBlockState
		if !riding && !ent.stand.Marker && !ent.stand.NoGravity {
			state = ent.w.BlockAt(rules.BlockOf(ent.stand.X), rules.BlockOf(ent.stand.Y), rules.BlockOf(ent.stand.Z))
		}
		s.notePortalTouch(nil, ent.uuid, ent.w, ent.stand.X, ent.stand.Y, ent.stand.Z, state)
		if kind, due := ent.portal.Step(state, rules.PortalTransitionTime, portalCooldownTicks); due {
			standTracker.unfile(ent)
			watchers := trackedWatchers(ent.tracked)
			travels = append(travels, armorStandPortalTravel{ent: ent, kind: kind, watchers: watchers})
			continue
		}
		from := ent.stand.Box()
		var ev []entity.ArmorStandEvent
		if riding {
			ev = ent.stand.RideStep(colliders[ent.w])
		} else {
			ev = ent.stand.Step(colliders[ent.w])
		}
		if len(ev) > 0 {
			var torn, fell, broke bool
			for _, item := range ev {
				switch item.Kind {
				case entity.ArmorStandVoided:
					fell, torn = true, true
				case entity.ArmorStandBroke:
					broke, torn = true, true
				case entity.ArmorStandDousedCauldron:
					cauldrons = append(cauldrons, cellSpot{ent.w, int32(item.X), int32(item.Y), int32(item.Z)})
				case entity.ArmorStandMeltedSnow:
					snows = append(snows, cellSpot{ent.w, int32(item.X), int32(item.Y), int32(item.Z)})
				case entity.ArmorStandSlid:
					slides = append(slides, honeySlide{ent.w, ent.stand.ID, ent.stand.X, ent.stand.Y, ent.stand.Z})
				case entity.ArmorStandLocated:
					located = append(located, standLocated{ent: ent, x: item.X, y: item.Y, z: item.Z, changed: item.Level, onGround: item.OnGround})
				}
			}
			if torn {
				t := tornStand{ent, trackedWatchers(ent.tracked)}
				if fell {
					voided = append(voided, t)
				}
				if broke {
					broken = append(broken, t)
				}
				standTracker.unfile(ent)
				continue
			}
		}
		if fall := ent.stand.LandedFall; fall > 0 {
			ent.stand.LandedFall = 0
			bodyLandings = append(bodyLandings, bodyLanding{w: ent.w, x: ent.stand.X, y: ent.stand.Y, z: ent.stand.Z,
				halfWidth: ent.stand.HalfWidth(), stand: true, silent: ent.look.silent, fall: fall})
		}
		ent.onFire = ent.stand.Burning || ent.look.visualFire
		if !riding && ent.stand.OnGround && !ent.stand.Marker && !ent.stand.NoGravity {
			if st, ok := groundStepOf(ent.w, ent.stand.X, ent.stand.Y, ent.stand.Z, ent.stand.HalfWidth(), true); ok {
				groundSteps = append(groundSteps, st)
			}
			if world.IsTurtleEgg(ent.w.BlockAt(rules.BlockOf(ent.stand.X), rules.BlockOf(ent.stand.Y-0.2), rules.BlockOf(ent.stand.Z))) {
				eggs = append(eggs, mobTrample{w: ent.w, x: ent.stand.X, y: ent.stand.Y, z: ent.stand.Z, plain: true})
			}
		}
		if !riding && !ent.stand.Marker && !ent.stand.NoGravity {
			if gx, gy, gz, ok := entity.EndGatewayInside(ent.w, from, ent.stand.Box()); ok {
				gates = append(gates, gatewayTouch{
					w: ent.w, x: gx, y: gy, z: gz, mu: &s.armorStandsMu,
					portal: &ent.portal, cooldown: portalCooldownTicks,
					move: func(to player.Position) { standTracker.gatewayMove(s, ent, to) },
				})
			}
		}
		alive = append(alive, ent)
	}
	s.armorStands = alive
	s.unlockTick(&s.armorStandsMu)
	out.send()
	s.runBodyLandings(bodyLandings)
	s.runGroundSteps(groundSteps)
	applyEach(s, eggs, (*Server).mobTrampledTurtleEgg)
	applyEach(s, slides, (*Server).slideHoney)

	var disks []mobDisk
	for _, l := range located {
		disks = append(disks, s.standLocated(l)...)
	}
	s.applyDisks(disks)
	applyEach(s, cauldrons, (*Server).douseCellCauldron)
	applyEach(s, snows, (*Server).meltCellSnow)

	for _, t := range broken {
		s.tellWatchers(t.ent.w, t.watchers, []outbound{{id: protocol.IDPlayRemoveEntities, data: removeEntitiesPayload([]int32{t.ent.stand.ID})}})
		s.breakArmorStandTail(t.ent, armorStandBreak{equipment: true, removed: true})
	}
	for _, t := range voided {
		s.stopSeatRiding(t.ent)
		s.tellWatchers(t.ent.w, t.watchers, []outbound{{id: protocol.IDPlayRemoveEntities, data: removeEntitiesPayload([]int32{t.ent.stand.ID})}})
	}
	s.touchGateways(gates)
	for _, tr := range travels {
		s.finishArmorStandTravel(tr.ent, tr.kind, tr.watchers)
	}
}

type tornStand struct {
	ent      *armorStandEntity
	watchers []uuid.UUID
}

type armorStandPortalTravel struct {
	ent      *armorStandEntity
	kind     rules.PortalKind
	watchers []uuid.UUID
}

func (s *Server) finishArmorStandTravel(ent *armorStandEntity, kind rules.PortalKind, watchers []uuid.UUID) {
	standTracker.crossPortal(s, ent, kind, func(b *armorStandEntity) { standTracker.register(s, b) }, func(to *world.World, at player.Position) (*armorStandEntity, bool) {
		twin := armorStandOfTag(s, to, armorStandTag(ent).Entries())
		if twin == nil {
			return nil, false
		}
		twin.stand.SetPos(at.X, at.Y, at.Z)
		twin.stand.Yaw = at.Yaw
		return twin, true
	}, &watchers)
}

func (s *Server) summonArmorStand(w *world.World, x, y, z float64, tag nbt.Compound, reason plugin.SpawnReason) (*armorStandEntity, error) {
	compound := summonTag(tag, armorStandEntityID, x, y, z)
	ent, err := summonLoaded(s, w, x, z, compound, armorStandOfTag, func(ent *armorStandEntity) uuid.UUID { return ent.uuid })
	if err != nil {
		return nil, err
	}
	ent.stand.SetPos(x, y, z)
	ent.spawnReason = spawnReasonCode(reason)
	standTracker.register(s, ent)
	s.bodySpawned(ent.uuid, reason)
	return ent, nil
}

// Hold the stands lock while saving a registered stand.
func (s *Server) armorStandTwinAt(ent *armorStandEntity, to *dimension, pos player.Position) *armorStandEntity {
	return tagTwin(armorStandOfTag(s, to.w, armorStandTag(ent).Entries()), func(twin *armorStandEntity) { twin.stand.SetPos(pos.X, pos.Y, pos.Z) })
}

func (s *Server) teleportArmorStand(ent *armorStandEntity, to player.Position, by string, move command.Move) {
	standTracker.teleport(s, ent, func() {
		ent.stand.SetPos(to.X, to.Y, to.Z)
		ent.stand.VX, ent.stand.VY, ent.stand.VZ = move.Carry(ent.stand.VX, ent.stand.VY, ent.stand.VZ)
		ent.stand.Yaw, ent.look.pitch = to.Yaw, to.Pitch
		if move.Command {
			ent.stand.OnGround = true
		}
	})
	logTeleported("armor stand", to, by)
}

func logTeleported(kind string, to player.Position, by string, extra ...any) {
	if !slog.Default().Enabled(context.Background(), slog.LevelDebug) {
		return
	}
	slog.Debug(kind+" teleported", append([]any{"x", to.X, "y", to.Y, "z", to.Z, "by", by}, extra...)...)
}

func (c *client) nameArmorStand(target int32, held protocol.ItemStack) bool {
	s := c.srv
	s.armorStandsMu.Lock()
	ent := standTracker.byIDLocked(s, c.theWorld(), target)
	if ent == nil || !c.armorStandWithinReach(ent, false) {
		s.armorStandsMu.Unlock()
		return false
	}
	was := ent.custom
	ent.custom = customNameOfStack(held)
	ent.custom.visible = was.visible
	var b protocol.Buffer
	b.PutVarInt(ent.stand.ID)
	ent.custom.putMetadata(&b, was)
	b.EndMetadata()
	s.armorStandsMu.Unlock()
	s.broadcastWorld(c.theWorld(), protocol.IDPlayEntityMetadata, b.Bytes())
	return true
}

func standKnockbackScale(a *entity.ArmorStand) float64 {
	if attrs := a.Attributes(); attrs != nil {
		return rules.KnockbackScale(attrs)
	}
	return 1
}

func (s *Server) douseArmorStand(w *world.World, id int32) {
	s.armorStandsMu.Lock()
	ent := standTracker.byIDLocked(s, w, id)
	if ent == nil || ent.stand.FireTicks <= 0 {
		s.armorStandsMu.Unlock()
		return
	}
	ent.stand.FireTicks, ent.stand.Burning = 0, false
	x, y, z := ent.stand.X, ent.stand.Y, ent.stand.Z
	s.armorStandsMu.Unlock()
	s.broadcastSoundPacketExcept(w, nil, s.extinguishSound(protocol.SoundCategoryNeutral, x, y, z))
}
