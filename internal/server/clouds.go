package server

import (
	"cmp"
	"maps"
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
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

type cloudEntity struct {
	bodySeat
	vx, vy, vz float64
	flame      bool

	ownerDragon bool
	cloud       *entity.Cloud
	w           *world.World
	uuid        uuid.UUID

	colour int32

	contents protocol.PotionContents

	durationScale float32

	customParticle nbt.Tag

	ownerUUID uuid.UUID
	bodyTrack[cloudShown]
	fresh bool

	tags nbt.StringSet

	custom customName
	look   entityLook
	entityCounters
}

type cloudShown struct {
	radius    float32
	waiting   bool
	silent    bool
	flags     uint8
	noGravity bool
}

var cloudUnshown = cloudShown{radius: entity.CloudStartRadius}

var cloudTracker = trackedKind[*cloudEntity, cloudShown]{
	admitsType:  func(typ string) bool { return typ == cloudEntityID },
	rangeChunks: entity.CloudTracking,
	lock:        func(s *Server) *sync.Mutex { return &s.arrowsMu },
	list:        func(s *Server) *[]*cloudEntity { return &s.clouds },
	chunks:      func(s *Server) *entity.ChunkIndex[*cloudEntity] { return &s.cloudChunks },
	filing:      func(it *cloudEntity) *entity.Filing { return &it.cloud.Filing },
	uuid:        func(it *cloudEntity) uuid.UUID { return it.uuid },
	track:       func(it *cloudEntity) *bodyTrack[cloudShown] { return &it.bodyTrack },
	world:       func(it *cloudEntity) *world.World { return it.w },
	id:          func(it *cloudEntity) int32 { return it.cloud.ID },
	dead:        func(it *cloudEntity) bool { return it.cloud.Dead },
	box:         func(it *cloudEntity) [6]float64 { return corners(it.cloud.Box().Corners()) },
	pose:        func(it *cloudEntity) bodyPose { return bodyPose{x: it.cloud.X, y: it.cloud.Y, z: it.cloud.Z} },
	pairing:     cloudPairing,
	seat:        (*cloudEntity).riderSeat,
	own:         (*cloudEntity).cloudState,
}

func cloudPairing(it *cloudEntity) []outbound {
	return it.seatPairing(spawnAndMetadata(cloudSpawnPayload(it), cloudSpill(it, cloudUnshown, true)))
}

func cloudSpawnPayload(it *cloudEntity) []byte {
	c := it.cloud
	return spawnEntityPayload(spawnEntity{
		id: c.ID, uuid: it.uuid, typ: protocol.EntityTypeAreaEffectCloud,
		x: c.X, y: c.Y, z: c.Z,
	})
}

func cloudSpill(it *cloudEntity, told cloudShown, particle bool) []byte {
	return cloudMetadataTable(it, told, particle, customName{})
}

func cloudMetadataTable(it *cloudEntity, told cloudShown, particle bool, name customName) []byte {
	c := it.cloud
	var b protocol.Buffer
	b.PutVarInt(c.ID)
	wrote := it.look.silent != told.silent || it.look.noGravity != told.noGravity
	if flags := it.look.flags(false); flags != told.flags {
		b.PutMetadata(protocol.MetadataIndexEntityFlags, protocol.MetadataByte)
		b.PutU8(flags)
		wrote = true
	}
	it.look.putSilent(&b, told.silent)
	it.look.putNoGravity(&b, told.noGravity)
	if c.Radius() != told.radius || particle && it.dragonParticle() {
		b.PutMetadata(protocol.MetadataIndexCloudRadius, protocol.MetadataFloat)
		b.PutF32(c.Radius())
		wrote = true
	}
	if c.Waiting != told.waiting {
		b.PutMetadata(protocol.MetadataIndexCloudWaiting, protocol.MetadataBoolean)
		b.PutBool(c.Waiting)
		wrote = true
	}
	if particle {
		it.custom.putMetadata(&b, name)
		b.PutMetadata(protocol.MetadataIndexCloudParticle, protocol.MetadataParticle)
		if id, data, ok := registry.ParticleOptions(it.customParticle); ok {
			b.PutVarInt(id)
			b.PutRaw(data)
		} else {
			b.PutVarInt(protocol.ParticleEntityEffect)
			b.PutI32(it.colour | -0x1000000)
		}
		wrote = true
	}
	b.EndMetadata()
	if !wrote {
		return nil
	}
	return b.Bytes()
}

func (it *cloudEntity) cloudState() cloudShown {
	return cloudShown{radius: it.cloud.Radius(), waiting: it.cloud.Waiting, silent: it.look.silent, flags: it.look.flags(false), noGravity: it.look.noGravity}
}

func (s *Server) spawnCloud(w *world.World, x, y, z float64, effects []effect.Instance, colour int32, contents protocol.PotionContents, durationScale float32, ownerUUID uuid.UUID) {
	it := &cloudEntity{
		cloud:         entity.NewCloud(s.nextEntity(), x, y, z, effects),
		w:             w,
		uuid:          uuid.New(),
		colour:        colour,
		contents:      contents,
		durationScale: durationScale,
		ownerUUID:     ownerUUID,
		fresh:         true,
	}
	s.registerCloud(it)
}

const (
	creeperCloudRadius        = 2.5
	creeperCloudRadiusOnUse   = -0.5
	creeperCloudWaitTime      = 10
	creeperCloudDuration      = 300
	creeperCloudDurationScale = 0.25
)

type creeperCloud struct {
	w       *world.World
	x, y, z float64
	effects []effect.Instance
}

func (s *Server) spawnCreeperCloud(c creeperCloud) {
	contents := protocol.PotionContents{Potion: protocol.NoPotion}
	for _, in := range c.effects {
		contents.CustomEffects = append(contents.CustomEffects, effect.WireSpec(in))
	}
	var instances []effect.Instance
	for _, in := range rules.PotionInstances(contents) {
		instances = append(instances, rules.LingeringInstance(effect.Clone(in), creeperCloudDurationScale))
	}
	cloud := entity.NewCloud(s.nextEntity(), c.x, c.y, c.z, instances)
	cloud.WaitTime, cloud.Duration, cloud.RadiusOnUse = creeperCloudWaitTime, creeperCloudDuration, creeperCloudRadiusOnUse
	cloud.Restore(0, creeperCloudRadius, -creeperCloudRadius/creeperCloudDuration)
	s.registerCloud(&cloudEntity{cloud: cloud, w: c.w, uuid: uuid.New(), fresh: true,
		colour: rules.PotionColour(contents), contents: contents, durationScale: creeperCloudDurationScale})
}

func (s *Server) cloudOfTag(w *world.World, compound nbt.Compound) *cloudEntity {
	return s.buildCloudOfTag(w, compound, true)
}

func (s *Server) buildCloudOfTag(w *world.World, compound nbt.Compound, upgradeLegacy bool) *cloudEntity {
	x, y, z, ok := entityPositionOfTag(compound)
	if !ok {
		return nil
	}
	identity, ok := entityUUIDOfTag(compound)
	if !ok {
		return nil
	}
	it := &cloudEntity{cloud: entity.NewCloud(s.nextEntity(), x, y, z, nil), w: w, uuid: identity}
	applyCloudTagWith(it, compound, upgradeLegacy)
	it.cloud.Restore(it.cloud.TickCount, it.cloud.Radius(), it.cloud.RadiusPerTick)
	return it
}

func applyCloudTag(it *cloudEntity, compound nbt.Compound) {
	applyCloudTagWith(it, compound, false)
}

func applyCloudTagWith(it *cloudEntity, compound nbt.Compound, upgradeLegacy bool) {
	it.entityCounters = entityCountersOf(compound)
	it.look = entityLookOf(compound)
	it.vx, it.vy, it.vz = entityMotionOfTag(compound)
	if x, y, z, ok := entityPositionOfTag(compound); ok {
		it.cloud.SetPos(x, y, z)
	}
	contents := protocol.PotionContents{Potion: protocol.NoPotion}
	if saved, ok := compound["potion_contents"]; ok {
		if read, ok := registry.PotionContentsOf(saved); ok {
			contents = read
		}
	}
	scale := floatFieldOr(compound, "potion_duration_scale", 1)
	var effects []effect.Instance
	for _, in := range rules.PotionInstances(contents) {
		effects = append(effects, rules.LingeringInstance(effect.Clone(in), scale))
	}
	cloud := it.cloud
	cloud.Effects = effects
	cloud.Duration = intFieldOr(compound, "Duration", -1)
	cloud.WaitTime = intFieldOr(compound, "WaitTime", 20)
	cloud.Reapplication = intFieldOr(compound, "ReapplicationDelay", 20)
	cloud.DurationOnUse = intFieldOr(compound, "DurationOnUse", 0)
	cloud.RadiusOnUse = float32(floatFieldOr(compound, "RadiusOnUse", 0))
	cloud.Reload(intFieldOf(compound, "Age"), float32(floatFieldOr(compound, "Radius", 3)), float32(floatFieldOr(compound, "RadiusPerTick", 0)))
	it.contents, it.durationScale, it.colour = contents, float32(scale), rules.PotionColour(contents)
	owner := entityUUIDFieldOf(compound, "Owner")
	if owner != it.ownerUUID {
		it.ownerDragon = false
	}
	it.ownerUUID = owner
	it.tags.Reset(tagsOfTag(compound))
	it.custom = customNameOfTag(compound)
	it.customParticle = nil
	if tag := compound["custom_particle"]; tag != nil {
		if upgradeLegacy {
			tag = upgradeLegacyCloudParticle(tag)
		}
		if _, _, ok := registry.ParticleOptions(tag); ok {
			it.customParticle = tag
		}
	}
}

func upgradeLegacyCloudParticle(tag nbt.Tag) nbt.Tag {
	particle, ok := nbt.CompoundView(tag)
	if !ok {
		return tag
	}
	bs, has := particle["block_state"]
	if !has {
		return tag
	}
	if _, _, valid := registry.BlockStateOfCodec(bs); valid {
		return tag
	}
	state, ok := registry.StateOfTag(bs)
	if !ok {
		return tag
	}
	upgraded := maps.Clone(particle)
	upgraded["block_state"] = registry.BlockStateCodecTag(state)
	return upgraded
}

func (s *Server) registerCloud(it *cloudEntity) { cloudTracker.register(s, it) }

func (s *Server) arrowOrCloudBoxTaken(w *world.World, box entity.AABB) bool {
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	for _, it := range s.clouds {
		if it.w == w && !it.cloud.Dead && box.Crosses(it.cloud.Box()) {
			return true
		}
	}
	for _, it := range s.arrows {
		if it.w == w && !it.arrow.Dead && box.Crosses(entity.NewAABB(it.arrow.BlastBox())) {
			return true
		}
	}
	return false
}

func (s *Server) killCloud(it *cloudEntity) {
	s.arrowsMu.Lock()
	it.cloud.Dead = true
	cloudTracker.unfile(it)
	s.clouds = slices.DeleteFunc(s.clouds, func(o *cloudEntity) bool { return o == it })
	s.arrowsMu.Unlock()
	s.entityDestroyed(it.uuid)
	s.broadcastWorld(it.w, protocol.IDPlayRemoveEntities,
		removeEntitiesPayload([]int32{it.cloud.ID}))
}

func (s *Server) teleportCloud(it *cloudEntity, to player.Position, by string) {
	cloudTracker.teleport(s, it, func() {
		it.cloud.SetPos(to.X, to.Y, to.Z)
		it.look.yaw, it.look.pitch = to.Yaw, to.Pitch
	})
}

func (s *Server) cloudTwinAt(it *cloudEntity, to *dimension, pos player.Position) *cloudEntity {
	body := *it.cloud
	body.ID = s.nextEntity()
	body.SetPos(pos.X, pos.Y, pos.Z)
	return &cloudEntity{
		cloud: &body, w: to.w, uuid: it.uuid,
		vx: it.vx, vy: it.vy, vz: it.vz, flame: it.flame, ownerDragon: it.ownerDragon,
		colour: it.colour, contents: it.contents, durationScale: it.durationScale,
		customParticle: it.customParticle, ownerUUID: it.ownerUUID, fresh: it.fresh,
		tags: nbt.NewStringSet(it.tags.Values()), custom: it.custom, look: it.look,
		entityCounters: it.entityCounters,
	}
}

func (s *Server) tickClouds() {
	s.lockTick(&s.arrowsMu)
	none := len(s.clouds) == 0
	s.unlockTick(&s.arrowsMu)
	if none {
		return
	}

	s.mu.RLock()
	clients := make([]*client, 0, len(s.clients))
	byUUID := make(map[uuid.UUID]*client, len(s.clients))
	for id, c := range s.clients {
		clients = append(clients, c)
		byUUID[id] = c
	}
	s.mu.RUnlock()

	watchers := make(map[*world.World][]cloudWatcher)
	for _, c := range clients {
		if c.player == nil {
			continue
		}
		pos := c.player.Position()
		watchers[c.theWorld()] = append(watchers[c.theWorld()], cloudWatcher{
			c: c, pos: pos, chunkRadius: c.chunkRadius(),
		})
	}
	near := nearbyWorlds(watchers, func(w cloudWatcher) trackingWatcher {
		return trackingWatcher{c: w.c, x: w.pos.X, z: w.pos.Z, chunkRadius: w.chunkRadius}
	})
	defer releaseNearbyWorlds(near)

	mannequins := s.mannequinTargets(nil)
	lnd := &cloudLanding{mannequins: mannequins, byUUID: byUUID}
	var (
		out   trackSends
		drops []cloudDrop

		held []heldCloudApply
	)
	var scratch *cloudWorldTargets
	s.lockTick(&s.arrowsMu)
	s.lockTick(&s.mobsMu)
	alive := s.clouds[:0]
	for _, it := range s.clouds {
		if it.cloud.Dead {
			cloudTracker.unfile(it)
			continue
		}
		if it.fresh {
			// Leave clouds added this tick for the next pass.
			it.fresh = false
			alive = append(alive, it)
			continue
		}
		it.tickCooldown()
		if it.fire > restingFire {
			it.fire = restingFire // vanilla: Entity.baseTick, EntityTypes.AREA_EFFECT_CLOUD
		}
		dim := s.dimensionOfWorld(it.w)
		var (
			wt      *cloudWorldTargets
			reached []entity.CloudTarget
		)
		if it.riding() {
			it.vx, it.vy, it.vz = 0, 0, 0
		}
		if radius, apply := it.cloud.Advance(); apply {
			if scratch == nil {
				scratch = &cloudWorldTargets{
					mobsByID:    make(map[int32]*entity.Mob),
					clientsByID: make(map[int32]*client),
				}
			}
			wt = scratch
			wt.fill(it.cloud, dim, it.w, mannequins, watchers[it.w])
			reached = it.cloud.Apply(radius, wt.targets)
		}
		if s.plugins != nil && s.plugins.Has(pluginruntime.AreaEffectCloudApply) && len(reached) > 0 {
			held = append(held, s.holdCloudApply(it, dim, wt, reached))
			scratch = nil // the held reach keeps these targets
		} else if len(reached) > 0 {
			lnd.land(it, dim, wt, reached)
		}

		body := cloudTracker.body(it)
		mt := body.teleportTick()
		for _, i := range body.watchers(near[it.w]) {
			w := watchers[it.w][i]
			if w.c.theWorld() != it.w {
				continue // crossed to another dimension since the snapshot
			}
			shown, told := it.tracked.get(w.c)
			if !told && it.cloud.Dead {
				continue
			}
			if _, seen := body.settle(w.c, w.pos.X, w.pos.Z, w.chunkRadius, &out); !seen || !told || it.cloud.Dead {
				continue
			}
			if mt.teleported {
				body.moveTold(shown, w.c, mt, &out)
			}
			if data := cloudSpill(it, shown.own, false); data != nil {
				*shown = body.record()
				out.moves.add(w.c, outbound{id: protocol.IDPlayEntityMetadata, data: data})
			}
		}
		if it.cloud.Dead {
			var paired []*client
			for _, i := range body.watchers(near[it.w]) {
				w := watchers[it.w][i]
				if _, told := it.tracked.get(w.c); told {
					paired = append(paired, w.c)
				}
			}
			drops = append(drops, cloudDrop{it: it, paired: paired})
			s.entityDestroyed(it.uuid)
			cloudTracker.unfile(it)
			continue
		}
		alive = append(alive, it)
	}
	s.clouds = alive
	s.unlockTick(&s.mobsMu)
	s.unlockTick(&s.arrowsMu)

	out.send()
	s.applyHeldClouds(held, lnd)
	applyEach(s, lnd.mannequinTells, (*Server).landMannequinEffects)
	for i, tell := range lnd.mobTells {
		s.tellSplashMob(lnd.tellWorlds[i], tell)
	}
	for _, hit := range lnd.instantHurts {
		s.tellThrownMobHit(hit)
	}
	for _, tell := range lnd.playerTells {
		s.landPlayerTell(tell)
	}
	for _, drop := range drops {
		for _, c := range drop.paired {
			c.sendIn(drop.it.w, protocol.IDPlayRemoveEntities,
				removeEntitiesPayload([]int32{drop.it.cloud.ID}))
		}
	}
}

type cloudWatcher struct {
	c           *client
	pos         player.Position
	chunkRadius int32
}

type cloudWorldTargets struct {
	targets     []entity.CloudTarget
	mobsByID    map[int32]*entity.Mob
	clientsByID map[int32]*client
	mobs        []*entity.Mob
}

func compareMobSections(a, b *entity.Mob) int {
	ax, bx := world.ChunkOf(a.X), world.ChunkOf(b.X)
	if c := cmp.Compare(ax, bx); c != 0 {
		return c
	}
	if c := cmp.Compare(uint32(world.ChunkOf(a.Z))&0x3FFFFF, uint32(world.ChunkOf(b.Z))&0x3FFFFF); c != 0 {
		return c
	}
	if c := cmp.Compare(uint32(world.ChunkOf(a.Y))&0xFFFFF, uint32(world.ChunkOf(b.Y))&0xFFFFF); c != 0 {
		return c
	}
	return cmp.Compare(a.ID, b.ID)
}

// The caller holds the mob lock.
func (wt *cloudWorldTargets) fill(c *entity.Cloud, dim *dimension, w *world.World, mannequins mannequinTargetSnapshot, watchers []cloudWatcher) {
	wt.targets = wt.targets[:0]
	clear(wt.mobsByID)
	clear(wt.clientsByID)
	wt.mobs = wt.mobs[:0]
	minX, minY, minZ, maxX, maxY, maxZ := c.Box().Corners()
	box := [6]float64{minX, minY, minZ, maxX, maxY, maxZ}
	area, indexed := smallChunkArea(&box)
	cloudBox := c.Box()
	dim.mobs.mobsInArea(area, indexed, func(m *entity.Mob) bool {
		bx0, by0, bz0, bx1, by1, bz1 := m.BlastBox()
		if !cloudBox.Crosses(entity.NewAABB(bx0, by0, bz0, bx1, by1, bz1)) {
			return true
		}
		wt.mobs = append(wt.mobs, m)
		return true
	})
	slices.SortFunc(wt.mobs, compareMobSections)
	for _, m := range wt.mobs {
		if !m.Alive() {
			continue
		}
		wt.targets = append(wt.targets, entity.CloudTarget{
			ArrowTarget: entity.MobTarget(m.ID, mobEntityType(m.Type), m),
			FeetX:       m.X, FeetZ: m.Z,
		})
		wt.mobsByID[m.ID] = m
	}
	for _, target := range mannequins.byWorld[w] {
		wt.targets = append(wt.targets, entity.CloudTarget{ArrowTarget: target, FeetX: (target.MinX + target.MaxX) / 2, FeetZ: (target.MinZ + target.MaxZ) / 2})
	}
	for _, wa := range watchers {
		if wa.c.player.Vitals().Dead {
			continue
		}
		wt.targets = append(wt.targets, entity.CloudTarget{
			ArrowTarget: wa.c.projectileTarget(wa.pos, projectileUnhittable(wa.c)),
			FeetX:       wa.pos.X, FeetZ: wa.pos.Z,
		})
		wt.clientsByID[wa.c.player.EntityID] = wa.c
	}
}

type cloudLanding struct {
	mannequins     mannequinTargetSnapshot
	byUUID         map[uuid.UUID]*client
	mannequinTells []mannequinEffectTell
	mobTells       []splashMobTell
	tellWorlds     []*world.World
	playerTells    []splashPlayerTell

	instantHurts []thrownMobHit
}

func (l *cloudLanding) land(it *cloudEntity, dim *dimension, wt *cloudWorldTargets, reached []entity.CloudTarget) {
	mobsByID, clientsByID := wt.mobsByID, wt.clientsByID
	var src instantSource
	for i, target := range reached {
		var landing []effect.Instance
		for _, in := range it.cloud.Effects {
			if registry.MobEffectOf(in.ID).Instant {
				landing = append(landing, in)
			} else {
				landing = append(landing, effect.Clone(in))
			}
		}
		if i == 0 {
			src = cloudInstantSource(it, dim, l.byUUID[it.ownerUUID])
		}
		if target.Type == protocol.EntityTypeMannequin {
			l.mannequinTells = append(l.mannequinTells, mannequinEffectTell{w: it.w, ent: l.mannequins.byID[target.EntityID], effects: landing, scale: rules.CloudInstantScale, src: src})
			continue
		}
		if m := mobsByID[target.EntityID]; m != nil {
			hits, changes := landMobEffects(dim, it.w, m, landing, rules.CloudInstantScale, it.cloud.X, it.cloud.Z, src)
			l.instantHurts = append(l.instantHurts, hits...)
			if tell, ok := mobEffectTell(dim, m, changes); ok {
				l.mobTells = append(l.mobTells, tell)
				l.tellWorlds = append(l.tellWorlds, it.w)
			}
			continue
		}
		if c := clientsByID[target.EntityID]; c != nil {
			l.playerTells = append(l.playerTells, splashPlayerTell{c: c, effects: landing, scale: rules.CloudInstantScale, src: src})
		}
	}
}

func cloudInstantSource(it *cloudEntity, dim *dimension, ownerClient *client) instantSource {
	src := instantSource{bodyID: it.cloud.ID, ownerUUID: it.ownerUUID, bodyName: "entity.minecraft.area_effect_cloud", bodyX: it.cloud.X, bodyZ: it.cloud.Z}
	if ownerClient != nil {
		src.ownerID, src.ownerIsPlayer, src.ownerCreative = ownerClient.player.EntityID, true, creativeClient(ownerClient)
	} else if owner := dim.mobs.byUUID[it.ownerUUID]; owner != nil {
		src.ownerID, src.ownerMob = owner.ID, true
	}
	return src
}

type cloudDrop struct {
	it     *cloudEntity
	paired []*client
}
