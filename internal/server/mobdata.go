package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func mobTag(ent *mobEntity) nbt.Compound {
	return nbt.PlainCopy(mobTagIn(ent, nil)).(nbt.Compound)
}

func mobDataTag(ent *mobEntity) *nbt.OrderedCompound {
	return mobTagAs(ent, nil, "", commandEntityTag)
}

func mobTagIn(ent *mobEntity, book map[*entity.Mob]*mobEntity) *nbt.OrderedCompound {
	return mobPassengerTag(ent, book, saveEntityTag)
}

func mobPassengerTag(ent *mobEntity, book map[*entity.Mob]*mobEntity, mode entityTagMode) *nbt.OrderedCompound {
	return mobTagAs(ent, book, ent.mob.Type.Name(), mode)
}

func mobTagAs(ent *mobEntity, book map[*entity.Mob]*mobEntity, id string, mode entityTagMode) *nbt.OrderedCompound {
	m := ent.mob
	tag := nbt.NewOrderedCompound(28)
	x, z := m.X, m.Z
	if v := m.Vehicle; v != nil {
		x, z = v.X, v.Z
	}
	writeEntityBaseTag(tag, id,
		x, m.Y, z, m.VX, m.VY, m.VZ,
		m.Yaw, m.Pitch, ent.uuid, m.OnGround, ent.portal.Cooldown, max(m.FireTicks, restingFire), 0, false)
	if ent.name != nil {
		tag.Set("CustomName", ent.name)
	}
	if ent.nameVisible {
		tag.Set("CustomNameVisible", boolTag(true))
	}
	m.SaveEntityFields(tag)
	putTags(tag, ent.tags.Values())
	if ent.locatorIcon.HasData() {
		tag.Set("locator_bar_icon", ent.locatorIcon.Tag())
	}
	putEntityPluginData(tag, mode == saveEntityTag, ent.spawnReason, ent.origin)
	for _, key := range nbt.HashOrderedKeys(ent.saved) {
		if key != "attributes" {
			tag.Set(key, nbt.Copy(ent.saved[key]))
		}
	}
	m.SaveWith(tag, func() int64 { return mobGameTime(ent) }, ent.saved["attributes"], func() { ent.saveAttributes(tag) }, func() { putLeash(tag, ent.savedLeash()) }, func() { ent.saveRaid(tag) })
	if len(ent.carriedPassengers) > 0 || (book != nil && len(m.Passengers) > 0) {
		passengerMode := mode
		if mode == lootEntityTag {
			passengerMode = saveEntityTag
		}
		list := nbt.List{Elem: nbt.TypeCompound}
		if book != nil {
			for _, p := range m.Passengers {
				if pe, ok := book[p]; ok {
					list.Items = append(list.Items, mobPassengerTag(pe, book, passengerMode))
				}
			}
		}
		list.Items = append(list.Items, passengerMode.carriedPassengerTags(ent.carriedPassengers)...)
		if len(list.Items) > 0 {
			tag.Set(passengersKey, list)
		}
	}
	return tag
}

func (ent *mobEntity) saveRaid(tag nbt.CompoundTag) {
	m := ent.mob
	if entity.IsRaiderType(m.Type) {
		wave, canJoin := 0, false
		if ent.raider != nil {
			wave, canJoin = ent.raider.wave, ent.raider.canJoin
		}
		tag.Set("Wave", nbt.Int(wave))
		tag.Set("CanJoinRaid", boolTag(canJoin))
		if ent.raider != nil {
			if ent.raider.raid != nil {
				tag.Set("RaidId", nbt.Int(ent.raider.raid.ID()))
			} else if ent.raider.savedRaid > 0 {
				tag.Set("RaidId", nbt.Int(ent.raider.savedRaid))
			}
		}
	}
}

func (ent *mobEntity) saveAttributes(tag nbt.CompoundTag) {
	m := ent.mob
	a := m.Attributes()
	loaded, _ := nbt.Get[nbt.List](tag.Entries(), "attributes")
	if a == nil {
		if !m.NativeAttributeInstances() && !m.Ticked() && len(loaded.Items) == 0 {
			return
		}
		a = m.BuildAttributes(savedAttributes(ent.saved))
	}
	if out := a.SaveInstances(&loaded, m.Ticked()); out != nil {
		tag.Set("attributes", *out)
	}
}

func mobOfTag(s *Server, w *world.World, compound nbt.Compound) *mobEntity {
	return loadMobOfTag(s, w, compound, false)
}

func loadMobOfTag(s *Server, w *world.World, compound nbt.Compound, deferScale bool) *mobEntity {
	id, _ := nbt.Get[nbt.String](compound, "id")
	kind := entity.MobTypeOf(string(id))
	if !entity.KnownMobKind(kind) {
		return nil
	}

	x, y, z, ok := entityPositionOfTag(compound)
	if !ok {
		x, y, z = 0, 0, 0
	}

	identity, ok := entityUUIDOfTag(compound)
	if !ok {
		identity = uuid.New()
	}

	eid := s.nextMobEntity(kind)
	ent := &mobEntity{
		mob:  entity.NewMob(kind, eid, x, y, z, s.entitySeed(eid)),
		w:    w,
		uuid: identity,
	}
	m := ent.mob
	m.SetParrotSoundRandom(s.envRng)
	structure := w != nil && nbt.BoolField(compound, world.StructureFinalizeKey)
	if structure {
		delete(compound, world.StructureFinalizeKey)
	}
	if nbt.BoolField(compound, entity.StructureNautilusKey) {
		m.Jockey = entity.JockeyStructureNautilus
	}
	delete(compound, entity.StructureNautilusKey)
	if deferScale {
		m.DeferLoadedScaleRefresh()
	}
	applyMobTag(m, ent, compound)
	if structure || kind == entity.TypeVillager && !m.Villager.Finalized && nbt.BoolField(compound, "AssignProfessionWhenSpawned") && w != nil {
		s.finalizeMobSpawn(w, ent, nil, true)
	}
	return ent
}

func mobGameTime(ent *mobEntity) int64 {
	if ent == nil || ent.w == nil {
		return 0
	}
	gameTime, _ := ent.w.Time()
	return gameTime
}

func applyMobTag(m *entity.Mob, ent *mobEntity, compound nbt.Compound) {
	if x, y, z, ok := entityPositionOfTag(compound); ok {
		m.SetPos(x, y, z)
	}
	m.VX, m.VY, m.VZ = entityMotionOfTag(compound)
	yaw, pitch := entityRotationOfTag(compound)
	m.Pitch = pitch
	m.SetLoadedYaw(yaw)
	if onGround, ok := nbt.ByteField(compound, "OnGround"); ok {
		m.OnGround, m.GroundGuess = onGround != 0, false
	}
	// A nil *world.World must remain nil through the entity.World interface.
	var w entity.World
	if ent.w != nil {
		w = ent.w
	}
	size := m.PhantomSize()
	m.LoadFrom(compound, w, func() int64 { return mobGameTime(ent) })
	m.SetMetadataNoGravity(nbt.BoolField(compound, "NoGravity"))
	m.SetMetadataFireTicks(fireOfTag(compound))
	ent.portal.Cooldown = portalCooldownOf(compound)
	if entity.IsRaiderType(m.Type) {
		wave, _ := nbt.IntField(compound, "Wave")
		raidID, _ := nbt.IntField(compound, "RaidId")
		ent.raider = &raiderRef{ent: ent, wave: int(wave), canJoin: nbt.BoolField(compound, "CanJoinRaid"), savedRaid: int(raidID)}
	}
	if name, ok := protocol.ComponentTextOf(protocol.CleanStyle(compound["CustomName"])); ok {
		ent.name = protocol.TextTag(name)
	} else {
		ent.name = nil
	}
	ent.mob.Named = ent.name != nil
	ent.nameVisible = nbt.BoolField(compound, "CustomNameVisible")
	ent.locatorIcon = player.LocatorIcon{}
	if icon, ok := nbt.Get[nbt.Compound](compound, "locator_bar_icon"); ok {
		ent.locatorIcon = player.LocatorIconFromTag(icon)
	}
	ent.tags.Reset(tagsOfTag(compound))
	readSpawnReason(&ent.spawnReason, compound)
	if ent.w != nil {
		readOrigin(&ent.origin, ent.w.DimensionName(), compound)
	}
	ent.readLeash(leashOfTag(compound))
	ent.saved = nil
	if compound != nil {
		ent.saved = make(nbt.Compound)
		for key, v := range compound {
			if _, dropped := mobDroppedKeys[key]; !dropped {
				ent.saved[key] = v
			}
		}
	}
	if m.PhantomSize() != size {
		m.SyncPhantomSize()
	}
}

var mobDroppedKeys = func() map[string]struct{} {
	set := make(map[string]struct{}, len(mobEntityTags)+len(entity.MobSavedKeys))
	for _, key := range mobEntityTags {
		set[key] = struct{}{}
	}
	for _, key := range entity.MobSavedKeys {
		set[key] = struct{}{}
	}
	return set
}()

var mobEntityTags = []string{
	"id", "Pos", "Motion", "Rotation", "Fire", "OnGround", "NoGravity", "PortalCooldown", "UUID",
	"Passengers", "CustomName", "CustomNameVisible", "Tags", "Wave", "CanJoinRaid", "RaidId", "locator_bar_icon", leashKey, spawnReasonNBTKey, originNBTKey,
}

func (s *Server) resolveVexOwners(mobs []*mobEntity) {
	var vexes []*mobEntity
	for _, ent := range mobs {
		if ent.mob.Type == entity.TypeVex {
			vexes = append(vexes, ent)
		}
	}
	if len(vexes) == 0 {
		return
	}
	// resolveOwner takes the player and mob locks, so it runs before the write.
	ids := make([]int32, len(vexes))
	for i, ent := range vexes {
		ids[i] = s.resolveOwner(ent.mob.VexOwnerUUID())
	}
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for i, ent := range vexes {
		ent.mob.SetVexOwner(ids[i])
	}
}

func (s *Server) relinkVexOwners() {
	var vexes []*mobEntity
	s.mobsMu.Lock()
	for _, dim := range s.allDims() {
		h := s.herdOf(dim.w)
		if h.vexes == 0 {
			continue
		}
		for _, ent := range h.book {
			if ent.mob.Type == entity.TypeVex {
				vexes = append(vexes, ent)
			}
		}
	}
	s.mobsMu.Unlock()
	if len(vexes) == 0 {
		return
	}
	s.resolveVexOwners(vexes)
}

func putMobNameMetadata(b *protocol.Buffer, ent *mobEntity) {
	if protocol.IsTextComponent(ent.name) {
		if data, err := nbt.EncodeNetwork(ent.name); err == nil {
			b.PutMetadata(protocol.MetadataIndexCustomName, protocol.MetadataOptionalText)
			b.PutBool(true)
			b.PutRaw(data)
		}
	}
	if ent.nameVisible {
		b.PutMetadata(protocol.MetadataIndexCustomNameVisible, protocol.MetadataBoolean)
		b.PutBool(true)
	}
}

func putMobAnimalMetadata(b *protocol.Buffer, m *entity.Mob) {
	if m.AgeLocked && entity.Ageable(m.Type) {
		b.PutMetadata(protocol.MetadataIndexAgeLocked, protocol.MetadataBoolean)
		b.PutBool(true)
	}
	variants, sounds, ok := entity.VariantRegistries(m.Type)
	if !ok {
		return
	}
	variantIndex, soundIndex, variantType, soundType := mobVariantSlots(m.Type)
	defaultVariant, defaultSound := entity.DefaultVariants(m.Type)
	if m.Variant != defaultVariant {
		if id := registryEntryID(variants, m.Variant); id >= 0 {
			b.PutMetadata(variantIndex, variantType)
			b.PutVarInt(id)
		}
	}
	if m.SoundVariant != defaultSound {
		if id := registryEntryID(sounds, m.SoundVariant); id >= 0 {
			b.PutMetadata(soundIndex, soundType)
			b.PutVarInt(id)
		}
	}
}

func registryEntryID(registryName, entry string) int32 {
	r, ok := registry.Get(registryName)
	if !ok {
		return -1
	}
	return r.ID(entry)
}

func (c *client) nameMob(ent *mobEntity, hand int32) error {
	held := c.heldItem(hand)
	if held.CustomName == nil {
		return nil
	}
	s := c.srv
	s.mobsMu.Lock()
	if ent.mob.Dead {
		s.mobsMu.Unlock()
		return nil
	}
	ent.name = protocol.TextTag(*held.CustomName)
	ent.mob.Persistence = true
	var b protocol.Buffer
	b.PutVarInt(ent.mob.ID)
	putMobNameMetadata(&b, ent)
	b.EndMetadata()
	s.mobsMu.Unlock()

	s.broadcastWorld(ent.w, protocol.IDPlayEntityMetadata, b.Bytes())
	if c.player.GameMode() == protocol.GameModeCreative {
		return nil
	}
	return c.consumeHeld(hand)
}

func mobCustomName(ent *mobEntity) (protocol.Text, string, bool) {
	return customNameTag(ent.name)
}

func customNameTag(tag nbt.Tag) (protocol.Text, string, bool) {
	if tag == nil {
		return protocol.Text{}, "", false
	}
	if text, ok := protocol.StyledTextOf(tag); ok {
		return text, protocol.PlainTextOf(tag), true
	}
	plain := protocol.PlainTextOf(tag)
	return protocol.Text{Text: plain}, plain, true
}

func mobDropChancesTag(m *entity.Mob) nbt.Compound { return m.DropChancesTag().Entries() }

func readDropChances(compound nbt.Compound) (chances [6]float32, body, saddle float32) {
	return entity.ReadDropChances(compound)
}

func dyeOfColour(colour string) uint8 { return entity.DyeOfColour(colour) }

func generateNaturalMobs(s *Server, w *world.World, pos world.ChunkPos) []*mobEntity {
	d := s.dimensionOfWorld(w)
	switch g := d.gen.(type) {
	case *world.OverworldGenerator:
		if g.Flat() != nil {
			return nil
		}
	case *world.NetherGenerator:
	default:
		return nil
	}
	if !w.BoolRule(world.RuleSpawnMobs) {
		return nil
	}

	w.Acquire(pos)
	defer w.Release(pos)
	mobs := entity.OriginalMobs(w, w.SeedValue(), entity.ChunkPos{X: pos.X, Z: pos.Z}, s.nextEntity,
		func(x, z float64) rules.LocalDifficulty {
			return rules.NewLocalDifficulty(w.Difficulty(), s.effectiveDifficultyAt(w, x, z))
		})
	return generatedHerd(s, w, mobs)
}

func generatedHerd(s *Server, w *world.World, mobs []*entity.Mob) []*mobEntity {
	herd := make([]*mobEntity, 0, len(mobs))
	for _, m := range mobs {
		m.SetParrotSoundRandom(s.envRng)
		herd = append(herd, &mobEntity{mob: m, w: w, uuid: uuid.New()})
		if m.Jockey == entity.JockeyBuiltRider {
			rider := m.Rider
			m.Jockey, m.Rider = entity.JockeyNone, nil
			rider.ID = s.nextEntity()
			entity.Ride(m, rider)
			herd = append(herd, &mobEntity{mob: rider, w: w, uuid: uuid.New()})
		}
	}
	return herd
}

func mobTagFields(ent *mobEntity) metaFields {
	var m metaFields
	m.add(protocol.MetadataIndexCustomName, protocol.MetadataOptionalText, func(b *protocol.Buffer) {
		if protocol.IsTextComponent(ent.name) {
			if data, err := nbt.EncodeNetwork(ent.name); err == nil {
				b.PutBool(true)
				b.PutRaw(data)
				return
			}
		}
		b.PutBool(false)
	})
	m.add(protocol.MetadataIndexCustomNameVisible, protocol.MetadataBoolean, func(b *protocol.Buffer) { b.PutBool(ent.nameVisible) })
	m.add(protocol.MetadataIndexSilent, protocol.MetadataBoolean, func(b *protocol.Buffer) { b.PutBool(ent.mob.Silent) })
	if entity.Ageable(ent.mob.Type) {
		m.add(protocol.MetadataIndexAgeLocked, protocol.MetadataBoolean, func(b *protocol.Buffer) { b.PutBool(ent.mob.AgeLocked) })
	}
	if variants, sounds, ok := entity.VariantRegistries(ent.mob.Type); ok {
		variantIndex, soundIndex, variantType, soundType := mobVariantSlots(ent.mob.Type)
		if id := registryEntryID(variants, ent.mob.Variant); id >= 0 {
			m.add(variantIndex, variantType, func(b *protocol.Buffer) { b.PutVarInt(id) })
		}
		if id := registryEntryID(sounds, ent.mob.SoundVariant); id >= 0 {
			m.add(soundIndex, soundType, func(b *protocol.Buffer) { b.PutVarInt(id) })
		}
	}
	return m
}

func mobVariantSlots(t entity.MobType) (variantIndex, soundIndex uint8, variantType, soundType int32) {
	switch t {
	case entity.TypeZombieNautilus:
		return protocol.MetadataIndexZombieNautilusVariant, 0, protocol.MetadataZombieNautilusVariant, 0
	case entity.TypeFrog:
		return protocol.MetadataIndexFrogVariant, 0, protocol.MetadataFrogVariant, 0
	case entity.TypeCow:
		return protocol.MetadataIndexCowVariant, protocol.MetadataIndexCowSoundVariant,
			protocol.MetadataCowVariant, protocol.MetadataCowSoundVariant
	case entity.TypePig:
		return protocol.MetadataIndexPigVariant, protocol.MetadataIndexPigSoundVariant,
			protocol.MetadataPigVariant, protocol.MetadataPigSoundVariant
	case entity.TypeWolf:
		return protocol.MetadataIndexWolfVariant, protocol.MetadataIndexWolfSoundVariant,
			protocol.MetadataWolfVariant, protocol.MetadataWolfSoundVariant
	case entity.TypeCat:
		return protocol.MetadataIndexCatVariant, protocol.MetadataIndexCatSoundVariant,
			protocol.MetadataCatVariant, protocol.MetadataCatSoundVariant
	}
	return protocol.MetadataIndexChickenVariant, protocol.MetadataIndexChickenSoundVariant,
		protocol.MetadataChickenVariant, protocol.MetadataChickenSoundVariant
}
