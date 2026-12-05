package server

import (
	"maps"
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
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// Take the fixtures lock below s.mu and outside other locks.
type fixtureEntity struct {
	bodySeat
	entity.Filing
	id          int32
	w           *world.World
	uuid        uuid.UUID
	kind        string
	typeID      int32
	rangeChunks int
	x, y, z     float64
	yaw         float32
	pitch       float32

	tag  nbt.Compound
	tags nbt.StringSet
	dead bool

	age int

	riders []*client

	mobRiders []*mobEntity
	seatedIDs []int32
	bodyTrack[struct{}]
}

var fixtureTracker = trackedKind[*fixtureEntity, struct{}]{
	admitsType: entity.FixtureKind,

	pistonBit:        pistonCushions,
	invalidatePiston: func(dim *dimension) { dim.pistons.fixtures.built = false },

	rangeOf: func(ent *fixtureEntity) int {
		return ent.rangeChunks
	},
	lock:   func(s *Server) *sync.Mutex { return &s.fixturesMu },
	list:   func(s *Server) *[]*fixtureEntity { return &s.fixtures },
	chunks: func(s *Server) *entity.ChunkIndex[*fixtureEntity] { return &s.fixtureChunks },
	filing: func(it *fixtureEntity) *entity.Filing { return &it.Filing },
	uuid:   func(it *fixtureEntity) uuid.UUID { return it.uuid },
	track:  func(ent *fixtureEntity) *bodyTrack[struct{}] { return &ent.bodyTrack },
	world:  func(ent *fixtureEntity) *world.World { return ent.w },
	id:     func(ent *fixtureEntity) int32 { return ent.id },

	dead: func(ent *fixtureEntity) bool {
		return ent.dead || ent.rangeChunks == 0
	},
	pose: func(ent *fixtureEntity) bodyPose {
		return bodyPose{x: ent.x, y: ent.y, z: ent.z, yaw: ent.yaw, pitch: ent.pitch}
	},
	pairing: fixturePairing,
	seat:    (*fixtureEntity).riderSeat,
}

func fixtureOfTag(s *Server, w *world.World, compound nbt.Compound) *fixtureEntity {
	id, _ := nbt.Get[nbt.String](compound, "id")
	if !entity.FixtureKind(string(id)) {
		return nil
	}
	x, y, z, ok := entityPositionOfTag(compound)
	if !ok {
		return nil
	}
	identity, has := entityUUIDOfTag(compound)
	if !has {
		identity = uuid.New()
	}
	yaw, pitch := entityRotationOfTag(compound)
	typeID := entity.FixtureTypeID(string(id))
	ent := &fixtureEntity{
		id: s.nextEntity(), w: w, uuid: identity, kind: string(id), typeID: typeID,
		rangeChunks: registry.EntityType(typeID).Size().TrackingRange,
		x:           x, y: y, z: z, yaw: yaw, pitch: pitch,
		tag: maps.Clone(compound), tags: nbt.NewStringSet(tagsOfTag(compound)),
	}
	delete(ent.tag, savedVehicleKey)
	s.resolveDisplayText(ent, ent.tag)
	return ent
}

// Release fixturesMu before a selector takes entity locks.
func (s *Server) resolveDisplayText(ent *fixtureEntity, tag nbt.Compound) {
	text, has := tag["text"]
	if ent.kind != entity.FixtureTextDisplay || !has {
		return
	}
	if cleaned, ok := protocol.ComponentTextOf(protocol.CleanStyle(text)); ok {
		text = protocol.TextTag(cleaned)
	}
	pos := player.Position{X: ent.x, Y: ent.y, Z: ent.z, Yaw: ent.yaw, Pitch: ent.pitch}
	minX, minY, minZ, maxX, maxY, maxZ := entity.FixtureBox(ent.kind, ent.tag, ent.x, ent.y, ent.z)
	src := &commandBlockSource{name: "Text Display"}
	if self := s.snapshot(nil, ent.tags, ent, ent.id, ent.kind, fixtureEnglishName(ent.kind), ent.uuid,
		s.dimensionOfWorld(ent.w).name, pos, box6(minX, minY, minZ, maxX, maxY, maxZ)); self != nil {
		src.self = self
	}
	src.worldScope = worldScope{srv: s, in: func() *dimension { return s.dimensionOfWorld(ent.w) }, by: src.Profile}
	src.pos = pos
	tag["text"] = command.ResolveComponent(src, text)
}

func fixtureTag(ent *fixtureEntity) *nbt.OrderedCompound {
	return fixtureTagAs(ent, ent.kind)
}

func fixtureTagAs(ent *fixtureEntity, id string) *nbt.OrderedCompound {
	return fixtureTagWithMode(ent, id, saveEntityTag)
}

func fixtureTagWithMode(ent *fixtureEntity, id string, mode entityTagMode) *nbt.OrderedCompound {
	invulnerableTime, _ := nbt.IntField(ent.tag, "invulnerable_time")
	tag := orderedEntityBaseTag(id, ent.x, ent.y, ent.z, 0, 0, 0, ent.yaw, ent.pitch,
		ent.uuid, false, 0, 0, int(invulnerableTime))
	for _, key := range []string{"Motion", "fall_distance", "Fire", "Air", "OnGround", "Invulnerable", "PortalCooldown", "invulnerable_time"} {
		if value, ok := ent.tag[key]; ok {
			tag.Set(key, value)
		}
	}
	customNameOfTag(ent.tag).put(tag)
	for _, key := range []string{"Silent", "NoGravity", "Glowing", "TicksFrozen", "HasVisualFire"} {
		if value, ok := ent.tag[key]; ok {
			tag.Set(key, value)
		}
	}
	putTags(tag, ent.tags.Values())
	if data, ok := ent.tag["data"]; ok {
		tag.Set("data", data)
	}
	entity.FixtureSaved(ent.kind, ent.tag, tag)
	for _, key := range nbt.HashOrderedKeys(ent.tag) {
		switch key {
		case "id", "Pos", "Rotation", "UUID", "Tags", "Team":
			continue
		case "NoAI", "CanPickUpLoot", "PersistenceRequired", "LeftHanded", "drop_chances",
			"leash", "home_pos", "home_radius", "DeathLootTable", "DeathLootTableSeed":
			continue
		case spawnReasonNBTKey, originNBTKey:
			if mode == commandEntityTag {
				continue
			}
		}
		if _, written := tag.Entries()[key]; !written {
			value := ent.tag[key]
			if riders, ok := value.(nbt.List); key == passengersKey && ok {
				riders.Items = mode.carriedPassengerTags(riders.Items)
				value = riders
			}
			tag.Set(key, value)
		}
	}
	return tag
}

func (s *Server) summonFixture(w *world.World, _ plugin.SpawnReason, name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	compound := summonTag(tag, name, x, y, z)
	if woken, fresh := s.wakeChunkOnce(s.dimensionOfWorld(w),
		world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}); fresh {
		s.registerWake(woken)
	}
	ent := fixtureOfTag(s, w, compound)
	if ent == nil {
		return 0, uuid.Nil, errNotSimulated
	}
	if s.summonDuplicate(ent.uuid) {
		return 0, uuid.Nil, command.ErrDuplicateUUID
	}
	s.registerFixture(ent)
	return ent.id, ent.uuid, nil
}

func fixturePairing(ent *fixtureEntity) []outbound {
	var b protocol.Buffer
	b.PutVarInt(ent.id)
	b.PutUUID(ent.uuid)
	b.PutVarInt(ent.typeID)
	b.PutF64(ent.x)
	b.PutF64(ent.y)
	b.PutF64(ent.z)
	b.PutLpVec3(0, 0, 0)
	b.PutAngle(ent.pitch)
	b.PutAngle(ent.yaw)
	b.PutAngle(0) // head yaw
	b.PutVarInt(0)
	packets := pairing(outbound{id: protocol.IDPlaySpawnEntity, data: b.Bytes()},
		outbound{id: protocol.IDPlayEntityMetadata, data: entity.FixtureMetadata(ent.id, ent.kind, ent.tag)})
	if len(ent.riders) > 0 {
		packets = append(packets, outbound{id: protocol.IDPlaySetPassengers, data: setPassengersPayload(ent.id, cushionRiderIDs(ent))})
	} else if len(ent.seatedIDs) > 0 {
		packets = append(packets, outbound{id: protocol.IDPlaySetPassengers, data: setPassengersPayload(ent.id, ent.seatedIDs)})
	}
	return bundle(ent.seatPairing(packets))
}

func (s *Server) registerFixture(ent *fixtureEntity) { fixtureTracker.register(s, ent) }

func (s *Server) killFixture(ent *fixtureEntity) {
	s.stopSeatRiding(ent)
	s.fixturesMu.Lock()
	s.removeFixtureLocked(ent)
	riders := slices.Clone(ent.riders)
	s.fixturesMu.Unlock()
	ejectCushionRiders(riders)
	s.broadcastWorld(ent.w, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{ent.id}))
}

func (s *Server) tickFixtureTracking() {
	s.lockTick(&s.fixturesMu)
	empty := len(s.fixtures) == 0
	s.unlockTick(&s.fixturesMu)
	if !empty {
		fixtureTracker.frozenPass(s, s.trackingWatchers())
	}
}

func (s *Server) fixtureSnapshot(ent *fixtureEntity, q *entityQuery) *entitySnapshot {
	typ := ent.kind
	if rejectsEntityHead(q, typ, ent.uuid, ent.tags) {
		return nil
	}
	if ent.dead {
		return nil
	}
	pos := player.Position{X: ent.x, Y: ent.y, Z: ent.z, Yaw: ent.yaw, Pitch: ent.pitch}
	minX, minY, minZ, maxX, maxY, maxZ := entity.FixtureBox(ent.kind, ent.tag, ent.x, ent.y, ent.z)
	e := s.snapshot(q, ent.tags, ent, ent.id, typ, fixtureEnglishName(ent.kind), ent.uuid,
		s.dimensionOfWorld(ent.w).name, pos, box6(minX, minY, minZ, maxX, maxY, maxZ))
	if e == nil {
		return nil
	}
	e.setCustomName(ent.tag["CustomName"])
	e.bind(&s.fixturesMu, &ent.tags, &fixtureEntityOps)
	return e
}

func (s *Server) fixtureLoot(ent *fixtureEntity) func() rules.LootEntity {
	return func() rules.LootEntity {
		s.fixturesMu.Lock()
		snap := s.fixtureSnapshot(ent, nil)
		s.fixturesMu.Unlock()
		if snap == nil {
			return rules.LootEntity{Type: ent.kind}
		}
		return command.LootEntityOf(snap)
	}
}

func fixtureEnglishName(kind string) string {
	switch kind {
	case entity.FixtureBlockDisplay:
		return "Block Display"
	case entity.FixtureItemDisplay:
		return "Item Display"
	case entity.FixtureTextDisplay:
		return "Text Display"
	case entity.FixtureInteraction:
		return "Interaction"
	case entity.FixtureOminousItemSpawner:
		return "Ominous Item Spawner"
	case entity.FixtureCushion:
		return "Cushion"
	}
	return "Marker"
}

func (s *Server) fixtureByEntityID(w *world.World, id int32, kind string) *fixtureEntity {
	s.fixturesMu.Lock()
	defer s.fixturesMu.Unlock()
	for _, ent := range s.fixtures {
		if ent.id == id && ent.w == w && !ent.dead && ent.kind == kind {
			return ent
		}
	}
	return nil
}

func (s *Server) fixtureBox(ent *fixtureEntity) (minX, minY, minZ, maxX, maxY, maxZ float64) {
	s.fixturesMu.Lock()
	defer s.fixturesMu.Unlock()
	return entity.FixtureBox(ent.kind, ent.tag, ent.x, ent.y, ent.z)
}

func (s *Server) recordInteraction(ent *fixtureEntity, key string, player uuid.UUID) {
	gameTime, _ := s.world.Time()
	s.fixturesMu.Lock()
	ent.tag[key] = nbt.Compound{
		"player":    nbt.UUIDToIntArray(player),
		"timestamp": nbt.Long(gameTime),
	}
	s.fixturesMu.Unlock()
}

func (c *client) attackInteraction(target int32) bool {
	s := c.srv
	ent := s.fixtureByEntityID(c.theWorld(), target, entity.FixtureInteraction)
	if ent == nil {
		return false
	}
	minX, minY, minZ, maxX, maxY, maxZ := s.fixtureBox(ent)
	if c.withinAttackRange(minX, minY, minZ, maxX, maxY, maxZ) {
		s.recordInteraction(ent, "attack", c.player.UUID)
		c.hurtEntityAdvancements(advancement.Entity{Loot: s.fixtureLoot(ent), Blow: &advancement.Blow{
			Dealt: 1, Taken: 1, Type: rules.DamageTypeGeneric, Attacker: c.LootEntity, Direct: c.LootEntity}})
	}
	return true
}

func (c *client) useInteraction(target, hand int32) bool {
	s := c.srv
	ent := s.fixtureByEntityID(c.theWorld(), target, entity.FixtureInteraction)
	if ent == nil {
		return false
	}
	held := c.heldItem(hand)
	pos := c.player.Position()
	minX, minY, minZ, maxX, maxY, maxZ := s.fixtureBox(ent)
	if rules.WithinEntityInteractionRange(c.entityRange(),
		pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z,
		minX, minY, minZ, maxX, maxY, maxZ) {
		s.recordInteraction(ent, "interaction", c.player.UUID)
		c.interactedWithEntityAdvancements(advancement.Entity{Loot: s.fixtureLoot(ent)}, held)
	}
	return true
}

func fixtureFields(ent *fixtureEntity) metaFields {
	fields := entity.FixtureFields(ent.kind, ent.tag, true)
	out := make(metaFields, len(fields))
	for i, f := range fields {
		out[i] = metaField{index: f.Index, typ: f.Type, value: f.Value}
	}
	return out
}

func (s *Server) setFixtureData(ent *fixtureEntity, data nbt.Compound) {
	data = maps.Clone(data)
	s.resolveDisplayText(ent, data)
	s.fixturesMu.Lock()
	if ent.dead {
		s.fixturesMu.Unlock()
		return
	}
	before := fixtureFields(ent)
	if entity.IsDisplayFixture(ent.kind) {
		before = slices.DeleteFunc(before, func(f metaField) bool { return f.index == entity.DisplayStartDelayIndex })
	}
	ent.tag = maps.Clone(data)
	fixtureTracker.invalidatePistonGrid(s, ent)
	if x, y, z, ok := entityPositionOfTag(data); ok && (x != ent.x || y != ent.y || z != ent.z) {
		ent.x, ent.y, ent.z = x, y, z
		ent.Refile(entity.ChunkAt(x, z))
		ent.teleported = true
	}
	if _, has := data["Rotation"]; has {
		if yaw, pitch := entityRotationOfTag(data); yaw != ent.yaw || pitch != ent.pitch {
			ent.yaw, ent.pitch = yaw, pitch
			ent.teleported = true
		}
	}
	if _, has := data["Tags"]; has {
		ent.tags.Reset(tagsOfTag(data))
	}
	payload := metadataChanges(ent.id, before, fixtureFields(ent))
	watchers := trackedWatchers(ent.tracked)
	w := ent.w
	s.fixturesMu.Unlock()
	s.sendEntityMetadata(w, watchers, payload)
}

func (s *Server) teleportFixture(ent *fixtureEntity, to player.Position) {
	fixtureTracker.teleport(s, ent, func() {
		ent.x, ent.y, ent.z, ent.yaw, ent.pitch = to.X, to.Y, to.Z, to.Yaw, to.Pitch
		ent.Refile(entity.ChunkAt(to.X, to.Z))
	})
}

func (s *Server) fixtureTwinAt(ent *fixtureEntity, to *dimension, pos player.Position) *fixtureEntity {
	tag := fixtureTag(ent)
	tag.Set("Pos", nbt.List{Elem: nbt.TypeDouble, Items: []nbt.Tag{nbt.Double(pos.X), nbt.Double(pos.Y), nbt.Double(pos.Z)}})
	tag.Set("Rotation", nbt.List{Elem: nbt.TypeFloat, Items: []nbt.Tag{nbt.Float(pos.Yaw), nbt.Float(pos.Pitch)}})
	return fixtureOfTag(s, to.w, tag.Entries())
}

func (s *Server) unlistFixtureLocked(ent *fixtureEntity) {
	ent.dead = true
	for i, v := range slices.Backward(s.fixtures) {
		if v == ent {
			fixtureTracker.unfile(ent)
			s.fixtures = slices.Delete(s.fixtures, i, i+1)
			break
		}
	}
}

func (s *Server) removeFixtureLocked(ent *fixtureEntity) {
	s.unlistFixtureLocked(ent)
	s.entityDestroyed(ent.uuid)
}
