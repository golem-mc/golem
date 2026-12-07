package servertest

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func ReadAmbient(t *testing.T, data []byte) (name string, category int32, x, y, z int32, volume, pitch float32) {
	t.Helper()
	s := DecodePlaySoundEffect(t, data)
	name = s.Name
	if s.RegistryID >= 0 {
		name, _ = SoundEventName(s.RegistryID)
	}
	return name, s.Category, s.X, s.Y, s.Z, s.Volume, s.Pitch
}

func BreedingPlayer(t *testing.T, gameMode, name, food string, count int32, setup ...func(*server.Server)) (*server.Server, *Client) {
	t.Helper()
	cfg := MobTestConfig()
	cfg.GameMode = gameMode
	srv, c := Join(t, cfg, name, setup...)
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	if food != "" {
		srv.GiveSlot(name, player.HotbarSlot,
			protocol.ItemStack{ItemID: MustItemID(t, food), Count: count})
	}
	return srv, c
}

func (c *Client) AwaitEntityEvent(entityID int32, status uint8) {
	c.T.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		if packetID != protocol.IDPlayEntityEvent {
			continue
		}
		r := protocol.NewReader(data)
		if got := r.ReadI32(); got != entityID {
			continue
		}
		if got := r.ReadU8(); got != status {
			c.T.Fatalf("entity event %d arrived for entity %d, want the status %d", got, entityID, status)
		}
		if err := r.Err(); err != nil {
			c.T.Fatalf("entity event: %v", err)
		}
		return
	}
	c.T.Fatalf("entity event %d for entity %d never arrived within %s", status, entityID, ExpectTimeout)
}

func (c *Client) AwaitSoundNamed(name string) (x, y, z int32, volume float32) {
	c.T.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		if packetID != protocol.IDPlaySoundEffect {
			continue
		}
		sound, category, sx, sy, sz, volume, _ := ReadAmbient(c.T, data)
		if sound != name {
			continue
		}
		if category != protocol.SoundCategoryNeutral {
			c.T.Errorf("the %s played in category %d, want the neutral a mob's own voice plays in", name, category)
		}
		return sx, sy, sz, volume
	}
	c.T.Fatalf("the sound %s never arrived within %s", name, ExpectTimeout)
	return 0, 0, 0, 0
}

func ReadSpawnEntity(t *testing.T, data []byte) (kind int32, e CapturedEntity, yaw, head float32) {
	t.Helper()
	r := protocol.NewReader(data)
	e = CapturedEntity{EntityID: r.ReadVarInt(), Uuid: r.ReadUUID()}
	kind = r.ReadVarInt()
	e.X, e.Y, e.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
	r.ReadLpVec3() // velocity
	r.ReadAngle()  // Pitch
	yaw, head = r.ReadAngle(), r.ReadAngle()
	r.ReadVarInt() // type-specific data
	if err := r.Err(); err != nil {
		t.Fatalf("spawn entity: %v", err)
	}
	return kind, e, yaw, head
}

func (c *Client) AwaitNextSpawn() (int32, CapturedEntity) {
	c.T.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if packetID != protocol.IDPlaySpawnEntity {
			continue
		}
		kind, e, _, _ := ReadSpawnEntity(c.T, data)
		return kind, e
	}
	c.T.Fatalf("no spawn entity arrived within %s", ExpectTimeout)
	return 0, CapturedEntity{}
}

func (c *Client) AwaitOneSoundNamed(names ...string) (name string, x, y, z int32, volume float32) {
	c.T.Helper()
	wanted := map[string]bool{}
	for _, n := range names {
		wanted[n] = true
	}
	for packetID, data := range c.Packets(ExpectTimeout) {
		if packetID != protocol.IDPlaySoundEffect {
			continue
		}
		sound, category, sx, sy, sz, vol, _ := ReadAmbient(c.T, data)
		if !wanted[sound] {
			continue
		}
		if category != protocol.SoundCategoryNeutral {
			c.T.Errorf("the %s played in category %d, want the neutral a mob's own voice plays in", sound, category)
		}
		return sound, sx, sy, sz, vol
	}
	c.T.Fatalf("none of the sounds %v ever arrived within %s", names, ExpectTimeout)
	return "", 0, 0, 0, 0
}

func HostileTestConfig() *config.Config {
	cfg := config.Default()
	cfg.OnlineMode = false
	return cfg
}

const HostileTicks = 400

var hostileTraffic = Background.Or(ChunkStream).Or(BlockChanges).Or(EntityMoves).With(
	protocol.IDPlayWorldEvent, protocol.IDPlaySetEntityMotion, protocol.IDPlayEntityAnimation,
	protocol.IDPlaySwingAnimation, protocol.IDPlayContainerSlot, protocol.IDPlayPingResponse)

var HostileSkip = hostileTraffic.With(protocol.IDPlayEntityEquipment).Has

type ZombieMetadata struct {
	EntityID  int32
	Health    float32
	HasHealth bool
	Flags     uint8
	HasFlags  bool
	OnFire    bool
	HasFire   bool
	Baby      bool
	HasBaby   bool
	HasPose   bool
}

func ReadZombieMetadata(c *Client, data []byte) ZombieMetadata {
	c.T.Helper()
	r := protocol.NewReader(data)
	m := ZombieMetadata{EntityID: r.ReadVarInt()}
	fields, ok := ReadMetadata(r)
	if !ok {
		c.T.Fatal("zombie metadata did not decode")
	}
	for _, e := range fields {
		index, fieldType := e.Index, e.Typ
		switch index {
		case protocol.MetadataIndexLivingHealth:
			if fieldType != protocol.MetadataFloat {
				c.T.Fatalf("health field type = %d, want %d (a float)", fieldType, protocol.MetadataFloat)
			}
			m.Health = e.FloatVal
			m.HasHealth = true
		case protocol.MetadataIndexMobFlags:
			if fieldType != protocol.MetadataByte {
				c.T.Fatalf("mob flags field type = %d, want %d (a byte)", fieldType, protocol.MetadataByte)
			}
			m.Flags = e.ByteVal
			m.HasFlags = true
		case protocol.MetadataIndexEntityFlags:
			if fieldType != protocol.MetadataByte {
				c.T.Fatalf("entity flags field type = %d, want %d (a byte)", fieldType, protocol.MetadataByte)
			}
			m.OnFire = e.ByteVal&protocol.EntityFlagOnFire != 0
			m.HasFire = true
		case protocol.MetadataIndexBaby:
			if fieldType != protocol.MetadataBoolean {
				c.T.Fatalf("baby field type = %d, want %d (a boolean)", fieldType, protocol.MetadataBoolean)
			}
			m.Baby = e.FlagVal
			m.HasBaby = true
		case protocol.MetadataIndexPose:
			if fieldType != protocol.MetadataPose {
				c.T.Fatalf("pose field type = %d, want %d (a pose)", fieldType, protocol.MetadataPose)
			}
			m.HasPose = true
		case protocol.MetadataIndexArrowCount:
			if fieldType != protocol.MetadataVarInt {
				c.T.Fatalf("arrow count field type = %d, want %d (a varint)", fieldType, protocol.MetadataVarInt)
			}
		default:
			if !IsVariantMetadata(fieldType) {
				c.T.Fatalf("unexpected metadata field %d of type %d", index, fieldType)
			}
		}
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("zombie metadata: %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("zombie metadata has %d bytes left over", r.Remaining())
	}
	return m
}

func ExpectHealthReport(c *Client, data []byte) HealthReport {
	c.T.Helper()
	r := protocol.NewReader(data)
	h := HealthReport{Health: r.ReadF32(), Food: r.ReadVarInt(), Saturation: r.ReadF32()}
	if err := r.Err(); err != nil {
		c.T.Fatalf("set health: %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("set health has %d bytes left over", r.Remaining())
	}
	return h
}

func (c *Client) ExpectHostilePacket(srv *server.Server, packetID int32, check func(*Client, []byte)) {
	c.T.Helper()
	found := false
	c.ReadTicksSkipping(srv, HostileTicks, HostileSkip, func(id int32, data []byte) bool {
		if id != packetID {
			return false
		}
		check(c, data)
		found = true
		return true
	})
	if !found {
		c.T.Fatalf("packet 0x%02X never arrived", packetID)
	}
}

var leashBackground = mobBackground.With(
	protocol.IDPlaySetHealth, protocol.IDPlayCombatEnter, protocol.IDPlayCombatEnd,
	protocol.IDPlayCombatDeath, protocol.IDPlayRespawn,
	protocol.IDPlaySyncPosition, protocol.IDPlaySetPassengers)

func (c *Client) ownMetadata(id int32, data []byte) bool {
	if id != protocol.IDPlayEntityMetadata {
		return false
	}
	body := protocol.NewReader(data).ReadVarInt()
	return body == c.PlayerEntityID || c.mobs[body]
}

func (c *Client) ExpectLinkPacket() (attached, holding int32) {
	c.T.Helper()
	r := protocol.NewReader(c.ExpectSkipping(protocol.IDPlaySetEntityLink, leashBackground, c.ownMetadata))
	attached, holding = r.ReadI32(), r.ReadI32()
	if err := r.Err(); err != nil {
		c.T.Fatalf("set entity link: %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("set entity link has %d bytes left over", r.Remaining())
	}
	return attached, holding
}

func (c *Client) ExpectTieAnswer() (attached, holding int32, slot int16, stack protocol.ItemStack) {
	c.T.Helper()
	var haveLink, haveSlot bool
	for gotID, rangeData := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		switch gotID {
		case protocol.IDPlaySetEntityLink:
			r := protocol.NewReader(rangeData)
			attached, holding = r.ReadI32(), r.ReadI32()
			if err := r.Err(); err != nil {
				c.T.Fatalf("set entity link: %v", err)
			}
			if r.Remaining() != 0 {
				c.T.Errorf("set entity link has %d bytes left over", r.Remaining())
			}
			haveLink = true
		case protocol.IDPlayContainerSlot:
			r := protocol.NewReader(rangeData)
			if got := r.ReadVarInt(); got != 0 {
				c.T.Fatalf("window ID = %d, want 0 (the player's own)", got)
			}
			r.ReadVarInt() // State ID, which only open windows are about
			slot = r.ReadI16()
			var ok bool
			stack, ok = r.ReadSlot()
			if !ok {
				c.T.Fatal("the corrected slot did not read back")
			}
			if err := r.Err(); err != nil {
				c.T.Fatalf("set container slot: %v", err)
			}
			if r.Remaining() != 0 {
				c.T.Errorf("set container slot has %d bytes left over", r.Remaining())
			}
			haveSlot = true
		case protocol.IDPlayEntityMetadata:
			id := protocol.NewReader(rangeData).ReadVarInt()
			if id != c.PlayerEntityID && !c.mobs[id] {
				c.T.Fatalf("metadata about body %d while waiting for a tie's answer", id)
			}
		default:
			if leashBackground.Has(gotID) {
				continue
			}
			c.T.Fatalf("unexpected packet 0x%02X while waiting for a tie's answer: % X", gotID, rangeData)
		}
		if haveLink && haveSlot {
			return attached, holding, slot, stack
		}
	}
	c.T.Fatalf("no tie's answer within %s", ExpectTimeout)
	return 0, 0, 0, protocol.ItemStack{}
}

type SpawnedKnot struct {
	EntityID int32
	X, Y, Z  float64
}

func ReadKnotSpawn(c *Client, data []byte) (SpawnedKnot, bool) {
	c.T.Helper()
	r := protocol.NewReader(data)
	var k SpawnedKnot
	k.EntityID = r.ReadVarInt()
	r.ReadUUID()
	if got := r.ReadVarInt(); got != protocol.EntityTypeLeashKnot {
		return SpawnedKnot{}, false
	}
	k.X, k.Y, k.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
	r.ReadLpVec3() // velocity, of which a knot has none
	r.ReadAngle()  // Pitch
	r.ReadAngle()  // Yaw
	r.ReadAngle()  // head yaw
	if got := r.ReadVarInt(); got != 0 {
		c.T.Errorf("knot spawn carries type data %d, want none", got)
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("spawn entity (knot): %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("spawn entity (knot) has %d bytes left over", r.Remaining())
	}
	if c.mobs == nil {
		c.mobs = map[int32]bool{}
	}
	c.mobs[k.EntityID] = true
	return k, true
}

func (c *Client) ExpectKnotSpawn() SpawnedKnot {
	c.T.Helper()
	data := c.ExpectSkipping(protocol.IDPlaySpawnEntity, leashBackground)
	k, ok := ReadKnotSpawn(c, data)
	if !ok {
		c.T.Fatalf("a spawn that is not a knot's while waiting for one: % X", data)
	}
	return k
}

func (c *Client) ExpectLeashDrop() ItemDrop {
	c.T.Helper()
	data := c.ExpectSkipping(protocol.IDPlaySpawnEntity, leashBackground.With(protocol.IDPlayEntityMetadata))
	k := ParseItemSpawn(data)
	if k.EntityID == 0 {
		c.T.Fatalf("a spawn that is not an item's while waiting for the lead: % X", data)
	}
	c.ReadDropStack(&k)
	return k
}

func (c *Client) AwaitKnotRemoval(entityID int32) bool {
	c.T.Helper()
	for gotID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		switch gotID {
		case protocol.IDPlayRemoveEntities:
			r := protocol.NewReader(data)
			for range r.ReadVarInt() {
				if got := r.ReadVarInt(); got == entityID {
					return true
				}
			}
		default:
			if leashBackground.Has(gotID) || gotID == protocol.IDPlaySetEntityLink {
				continue
			}
			c.T.Fatalf("unexpected packet 0x%02X while waiting for the knot to come down: % X", gotID, data)
		}
	}
	return false
}

func (c *Client) ExpectSummonedMob(typeID int32) int32 {
	c.T.Helper()
	r := protocol.NewReader(c.ExpectMobPacket(protocol.IDPlaySpawnEntity))
	id := r.ReadVarInt()
	r.ReadUUID()
	if got := r.ReadVarInt(); got != typeID {
		c.T.Fatalf("summoned entity type = %d, want %d", got, typeID)
	}
	return id
}

type EffectsWitness struct {
	Chat      []byte
	Effects   []MobEffect
	Particles map[int32][][2]int32
	bodies    map[int32]bool
}

func NewEffectsWitness() *EffectsWitness {
	return &EffectsWitness{Particles: map[int32][][2]int32{}, bodies: map[int32]bool{}}
}

func (w *EffectsWitness) Hears(entityID int32) {
	w.bodies[entityID] = true
}

func (w *EffectsWitness) Note(c *Client, packetID int32, data []byte) {
	c.T.Helper()
	switch packetID {
	case protocol.IDPlaySystemChat:
		w.Chat = data
	case protocol.IDPlayUpdateMobEffect:
		loaded := MobEffectFor(data)
		w.Effects = append(w.Effects, loaded)
		w.bodies[loaded.Entity] = true
	case protocol.IDPlayEntityMetadata:
		if m, mine := ReadBodyMetadata(c, data, w.bodies); mine && m.HasParticles {
			w.Particles[m.EntityID] = m.Particles
		}
	}
}

func (c *Client) Give(command string, bodies ...int32) *EffectsWitness {
	c.T.Helper()
	w := NewEffectsWitness()
	for _, id := range bodies {
		w.Hears(id)
	}
	c.ChatCommand(command)
	c.SettleAndCollect(func(id int32, data []byte) { w.Note(c, id, data) })
	return w
}

func MobEffectFor(data []byte) MobEffect {
	r := protocol.NewReader(data)
	return MobEffect{r.ReadVarInt(), r.ReadVarInt(), r.ReadVarInt(), r.ReadVarInt(), r.ReadU8()}
}

func (w *EffectsWitness) NoteCow(c *Client, packetID int32, data []byte, woken *int32) {
	c.T.Helper()
	if packetID == protocol.IDPlaySpawnEntity {
		r := protocol.NewReader(data)
		id := r.ReadVarInt()
		r.ReadUUID()
		if r.ReadVarInt() == protocol.EntityTypeCow {
			*woken = id
			w.Hears(id)
		}
		return
	}
	w.Note(c, packetID, data)
}

type BodyMetadata struct {
	EntityID     int32
	Health       float32
	HasHealth    bool
	HasAbsorb    bool
	Particles    [][2]int32
	HasParticles bool
	Ambient      bool
	HasAmbient   bool
}

func ReadBodyMetadata(c *Client, data []byte, bodies map[int32]bool) (BodyMetadata, bool) {
	c.T.Helper()
	r := protocol.NewReader(data)
	m := BodyMetadata{EntityID: r.ReadVarInt()}
	if !bodies[m.EntityID] {
		return m, false
	}
	fields, ok := ReadMetadata(r)
	if !ok || r.Remaining() != 0 {
		c.T.Fatalf("body metadata did not decode: %v", r.Err())
	}
	if e := MetaOf(fields, protocol.MetadataIndexEffectParticles); e != nil {
		if e.Typ != protocol.MetadataParticles {
			c.T.Fatalf("effect particles field type = %d, want %d", e.Typ, protocol.MetadataParticles)
		}
		m.Particles, m.HasParticles = e.Particles, true
	}
	if e := MetaOf(fields, protocol.MetadataIndexEffectAmbient); e != nil {
		if e.Typ != protocol.MetadataBoolean {
			c.T.Fatalf("effect ambient field type = %d, want %d", e.Typ, protocol.MetadataBoolean)
		}
		m.Ambient, m.HasAmbient = e.FlagVal, true
	}
	if e := MetaOf(fields, protocol.MetadataIndexLivingHealth); e != nil {
		if e.Typ != protocol.MetadataFloat {
			c.T.Fatalf("health field type = %d, want %d", e.Typ, protocol.MetadataFloat)
		}
		m.Health, m.HasHealth = e.FloatVal, true
	}
	return m, true
}

func IsVariantMetadata(fieldType int32) bool {
	switch fieldType {
	case protocol.MetadataCatVariant, protocol.MetadataCatSoundVariant,
		protocol.MetadataCowVariant, protocol.MetadataCowSoundVariant,
		protocol.MetadataPigVariant, protocol.MetadataPigSoundVariant,
		protocol.MetadataChickenVariant, protocol.MetadataChickenSoundVariant,
		protocol.MetadataWolfVariant, protocol.MetadataWolfSoundVariant,
		protocol.MetadataFrogVariant:
		return true
	}
	return false
}

var PoisonParticles = [][2]int32{{protocol.ParticleEntityEffect, -0x1000000 | 0x87A363}}

func (c *Client) EnterWorldSeeingMobFlags(entityID int32) uint8 {
	c.T.Helper()
	var flags uint8
	var found bool
	c.ReadJoin(func(packetID int32, data []byte) {
		if packetID != protocol.IDPlayEntityMetadata {
			return
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != entityID || found {
			return
		}
		if flags, found = ReadEntityFlags(r); !found {
			c.T.Fatal("the mob's spawn metadata carried no flags")
		}
	})
	c.MarkLoaded()
	if !found {
		c.T.Fatal("the join sent no flags for the mob")
	}
	return flags
}

func (c *Client) MobFlagsFromTell(command string, entityID int32) (uint8, bool) {
	c.T.Helper()
	var flags uint8
	var found bool
	c.ChatCommand(command)
	c.SettleAndCollect(func(id int32, data []byte) {
		if id != protocol.IDPlayEntityMetadata {
			return
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != entityID {
			return
		}
		if f, ok := ReadEntityFlags(r); ok {
			flags, found = f, true
		}
	})
	return flags, found
}

func MobByID(srv *server.Server, id int32) (server.TestMob, bool) {
	for _, m := range srv.Mobs() {
		if m.ID == id {
			return m, true
		}
	}
	return server.TestMob{}, false
}

func FixtureUUID(words ...int32) uuid.UUID {
	var id uuid.UUID
	for i, w := range words {
		binary.BigEndian.PutUint32(id[i*4:], uint32(w))
	}
	return id
}

func OverworldEntities(level string) string {
	return filepath.Join(level, "dimensions", "minecraft", "overworld", "entities")
}

func SavedMobsByUUID(t *testing.T, level string) map[uuid.UUID]nbt.Compound {
	t.Helper()
	paths, _ := filepath.Glob(filepath.Join(OverworldEntities(level), "r.*.*.mca"))
	mobs := map[uuid.UUID]nbt.Compound{}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if len(raw) < 8192 {
			continue
		}
		for index := range 1024 {
			offset := binary.BigEndian.Uint32(raw[index*4:]) >> 8
			if offset == 0 {
				continue
			}
			start := int(offset) * 4096
			size := int(binary.BigEndian.Uint32(raw[start:]))
			zr, err := zlib.NewReader(bytes.NewReader(raw[start+5 : start+4+size]))
			if err != nil {
				t.Fatalf("decompress %s chunk %d: %v", path, index, err)
			}
			data, err := io.ReadAll(zr)
			if err != nil {
				t.Fatalf("read %s chunk %d: %v", path, index, err)
			}
			_, tag, err := nbt.Decode(data)
			if err != nil {
				t.Fatalf("parse %s chunk %d: %v", path, index, err)
			}
			entities, _ := nbt.Get[nbt.List](tag.(nbt.Compound), "Entities")
			for _, item := range entities.Items {
				compound := item.(nbt.Compound)
				ids, _ := nbt.Get[nbt.IntArray](compound, "UUID")
				if len(ids) == 4 {
					mobs[FixtureUUID(ids...)] = compound
				}
			}
		}
	}
	return mobs
}

func (c *Client) JoinSeeingMobs(name string, want ...uuid.UUID) map[uuid.UUID]CapturedEntity {
	c.T.Helper()
	wanted := map[uuid.UUID]bool{}
	for _, id := range want {
		wanted[id] = true
	}
	got := map[uuid.UUID]CapturedEntity{}
	done := func() bool {
		for id := range wanted {
			if e, ok := got[id]; !ok || len(e.Meta) == 0 {
				return false
			}
		}
		return true
	}
	keep := func(packetID int32, data []byte) {
		r := protocol.NewReader(data)
		switch packetID {
		case protocol.IDPlaySpawnEntity:
			entityID := r.ReadVarInt()
			identity := r.ReadUUID()
			if wanted[identity] {
				got[identity] = CapturedEntity{EntityID: entityID, Uuid: identity}
			}
		case protocol.IDPlayEntityMetadata:
			entityID := r.ReadVarInt()
			for id, e := range got {
				if e.EntityID != entityID || len(e.Meta) > 0 {
					continue
				}
				entries, ok := ReadMetadata(r)
				if !ok {
					c.T.Fatalf("metadata for entity %d carries a field this reader does not know", entityID)
				}
				e.Meta = entries
				got[id] = e
			}
		}
	}
	c.ReadJoin(func(packetID int32, data []byte) {
		if packetID == protocol.IDPlayLogin && c.PlayerEntityID == 0 {
			c.PlayerEntityID = protocol.NewReader(data).ReadI32()
		}
		keep(packetID, data)
	})
	if !done() {
		c.CaptureWindow(15*time.Second, keep, done)
	}
	c.MarkLoaded()
	if !done() {
		c.T.Fatalf("the join showed %d of the %d wanted mobs", len(got), len(wanted))
	}
	return got
}

func ChunkRegionPath(level string, pos world.ChunkPos) string {
	rx, rz := strconv.Itoa(int(pos.X>>5)), strconv.Itoa(int(pos.Z>>5))
	return filepath.Join(level, "dimensions", "minecraft", "overworld", "region", "r."+rx+"."+rz+".mca")
}

func RelabelChunkGround(t *testing.T, level string, pos world.ChunkPos, fromY, toY int8, biome string) {
	t.Helper()
	path := ChunkRegionPath(level, pos)
	EditChunkRecord(t, path, pos, func(record []byte) []byte {
		if record[4] != 2 {
			t.Fatalf("the chunk's record compression is %d, want zlib", record[4])
		}
		zr, err := zlib.NewReader(bytes.NewReader(record[5:]))
		if err != nil {
			t.Fatalf("decompress the chunk: %v", err)
		}
		data, err := io.ReadAll(zr)
		if err != nil {
			t.Fatalf("read the chunk: %v", err)
		}
		_, tag, err := nbt.Decode(data)
		if err != nil {
			t.Fatalf("parse the chunk: %v", err)
		}
		root := tag.(nbt.Compound)
		sections, _ := nbt.Get[nbt.List](root, "sections")
		for i, item := range sections.Items {
			sec, ok := item.(nbt.Compound)
			if !ok {
				continue
			}
			y, _ := nbt.ByteField(sec, "Y")
			if int8(y) < fromY || int8(y) > toY {
				continue
			}
			sec["biomes"] = nbt.Compound{
				"palette": nbt.List{Elem: nbt.TypeString, Items: []nbt.Tag{nbt.String(biome)}},
			}
			sections.Items[i] = sec
		}
		encoded, err := nbt.Encode("", root)
		if err != nil {
			t.Fatalf("re-encode the chunk: %v", err)
		}
		var compressed bytes.Buffer
		w := zlib.NewWriter(&compressed)
		if _, err := w.Write(encoded); err != nil {
			t.Fatalf("compress the chunk: %v", err)
		}
		w.Close()
		out := append([]byte{0, 0, 0, 0, 2}, compressed.Bytes()...)
		binary.BigEndian.PutUint32(out[:4], uint32(len(out)-4))
		return out
	})
}

func MobTestConfig() *config.Config {
	cfg := config.Default()
	cfg.OnlineMode = false
	return cfg
}

var mobBackground = Background.Or(BlockChanges).Or(ChunkStream).Or(EntityMoves).With(
	protocol.IDPlaySoundEffect, protocol.IDPlayWorldEvent, protocol.IDPlayContainerSlot,
	protocol.IDPlayEntityEquipment, protocol.IDPlayRemoveEntities, protocol.IDPlaySystemChat,
	protocol.IDPlayEntityAnimation, protocol.IDPlaySwingAnimation, protocol.IDPlayLevelParticles,
	protocol.IDPlayDamageEvent, protocol.IDPlayHurtAnimation, protocol.IDPlayEntityEvent,
	protocol.IDPlaySetEntityMotion, protocol.IDPlaySetExperience, protocol.IDPlayPickupItem,
	protocol.IDPlayAckBlockChange, protocol.IDPlayBlockEntityData)

func (c *Client) ExpectMobPacket(packetID int32) []byte {
	c.T.Helper()
	data := c.ExpectSkipping(packetID, mobBackground, func(id int32, data []byte) bool {
		if packetID != protocol.IDPlaySpawnEntity {
			return id == protocol.IDPlayEntityMetadata && protocol.NewReader(data).ReadVarInt() == c.PlayerEntityID
		}
		body := protocol.NewReader(data).ReadVarInt()
		return (id == protocol.IDPlayEntityMetadata && (body == c.PlayerEntityID || c.mobs[body])) ||
			(id == protocol.IDPlayUpdateAttributes && c.mobs[body])
	})
	if packetID == protocol.IDPlaySpawnEntity {
		if c.mobs == nil {
			c.mobs = map[int32]bool{}
		}
		c.mobs[protocol.NewReader(data).ReadVarInt()] = true
	}
	return data
}

type SpawnedMob struct {
	DolphinGotFish                    bool
	DolphinMoistness                  int32
	Air                               int32
	EntityID                          int32
	Uuid                              uuid.UUID
	TypeID                            int32
	X, Y, Z                           float64
	Health                            float32
	SheepByte                         uint8
	HasSheepByte                      bool
	MooshroomVariant                  int32
	HasMooshroomVariant               bool
	RabbitType                        int32
	HasRabbitType                     bool
	GlowSquidDarkTicks                int32
	HasGlowSquidDarkTicks             bool
	CubeSize                          int32
	HasCubeSize                       bool
	GoatFlags                         map[uint8]bool
	FoxType, FoxFlags                 uint8
	HasFoxType, HasFoxFlags           bool
	Baby                              bool
	HasBaby                           bool
	LlamaStrength, LlamaVariant       int32
	HasLlamaStrength, HasLlamaVariant bool
	GolemFlags                        uint8
	HasGolemFlags                     bool
	ArmadilloState                    int32
	HasArmadilloState                 bool
	CopperWeather                     int
	Powered                           bool
	HasPowered                        bool
	Carried                           int32
	HasCarried                        bool
	SpeedAttribute                    float64
	Attributes                        map[int32]AttrEntry
	Variant, SoundVariant             int32
	TamableFlags                      uint8
	CatLying, CatRelaxing             bool
	CatCollar                         uint8
	HasCatCollar                      bool
	Trusting                          bool
	Owner                             uuid.UUID
	Name                              nbt.Tag
	NameVisible                       bool
	AgeLocked                         bool
	MobFlags                          uint8
	BaseFlags                         uint8
	NoGravity                         bool
	Pose                              int32
	FromBucket                        bool
	SalmonSize                        int32
	HasSalmonSize                     bool
	GuardianMoving                    bool
	GuardianTarget                    int32
	BeeFlags                          uint8
	ShulkerFace, ShulkerPeek          uint8
	ShulkerColor                      uint8
	ShulkerColorTold                  bool
	BlazeCharged                      bool
	GhastCharging                     bool
	WitherInvul                       int
	WitherTargets                     [3]int32
}

func (c *Client) ExpectMobSpawn(wantType int32) SpawnedMob {
	c.T.Helper()
	m := SpawnedMob{TypeID: wantType, Variant: -1, SoundVariant: -1}
	if wantType == int32(registry.EntityTypeDolphin) {
		m.DolphinMoistness = 2400
	}

	r := protocol.NewReader(c.ExpectMobPacket(protocol.IDPlaySpawnEntity))
	m.EntityID = r.ReadVarInt()
	if m.EntityID == 0 {
		c.T.Fatal("mob spawn ID = 0, want a real entity ID")
	}
	m.Uuid = r.ReadUUID()
	if m.Uuid == uuid.Nil {
		c.T.Error("mob spawn UUID = nil, want the one it was spawned as")
	}
	if got := r.ReadVarInt(); got != wantType {
		c.T.Errorf("spawned entity type = %d, want %d", got, wantType)
	}
	m.X, m.Y, m.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
	r.ReadLpVec3() // velocity, which a standing spawn carries none of
	r.ReadAngle()  // Pitch
	r.ReadAngle()  // Yaw
	r.ReadAngle()  // head yaw
	if got := r.ReadVarInt(); got != 0 {
		c.T.Errorf("mob spawn carries type data %d, want none", got)
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("spawn entity (mob): %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("spawn entity (mob) has %d bytes left over", r.Remaining())
	}

	c.ReadMobMetadataInto(&m, c.ExpectMobPacket(protocol.IDPlayEntityMetadata))

	gotID, entries := ReadAttributes(c.T, c.ExpectMobPacket(protocol.IDPlayUpdateAttributes))
	if gotID != m.EntityID {
		c.T.Errorf("attributes for entity %d, want %d", gotID, m.EntityID)
	}
	speed, ok := entries[protocol.AttributeMovementSpeed]
	if !ok {
		c.T.Fatalf("attributes %v lack movement_speed", entries)
	}
	m.SpeedAttribute = speed.Base
	m.Attributes = entries
	if len(speed.Modifiers) != 0 {
		c.T.Errorf("movement_speed modifiers = %v, want none", speed.Modifiers)
	}
	return m
}

func (c *Client) Attack(entityID int32) {
	c.T.Helper()
	c.Send(protocol.IDPlayAttackIn, func(b *protocol.Buffer) { b.PutVarInt(entityID) })
}

func (c *Client) Swing() {
	c.T.Helper()
	c.Send(protocol.IDPlayPunch, func(*protocol.Buffer) {})
}

func (c *Client) EnterWorldSeeingMob(name string, wantType int32) (SpawnedMob, bool) {
	c.T.Helper()
	var mob SpawnedMob
	seen := false
	var batchDone time.Time
	for packetID, data := range c.Packets(JoinTimeout) {
		c.T.Helper()
		if !batchDone.IsZero() && time.Since(batchDone) > 3*time.Second {
			break // whatever the join had to show, it has shown
		}
		if packetID == protocol.IDPlayChunkBatchFinished && batchDone.IsZero() {
			batchDone = time.Now()
			continue
		}
		switch packetID {
		case protocol.IDPlaySpawnEntity:
			r := protocol.NewReader(data)
			r.ReadVarInt() // Entity ID, re-read below for the mob's own
			r.ReadUUID()
			mobType := r.ReadVarInt()
			if wantType == 0 {
				switch mobType {
				case protocol.EntityTypeChicken, protocol.EntityTypeCow,
					protocol.EntityTypePig, protocol.EntityTypeSheep:
				default:
					continue // a player's body or an item, not an animal
				}
			} else if mobType != wantType {
				continue // a player's body, which the join also sends
			}
			mob = SpawnedMob{TypeID: mobType, Variant: -1, SoundVariant: -1}
			r = protocol.NewReader(data)
			mob.EntityID = r.ReadVarInt()
			mob.Uuid = r.ReadUUID()
			r.ReadVarInt() // the entity type, checked above
			mob.X, mob.Y, mob.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
		case protocol.IDPlayEntityMetadata:
			if !SeenMeta(mob) {
				continue // another entity's state, read past
			}
			c.ReadMobMetadataInto(&mob, data)
		case protocol.IDPlayUpdateAttributes:
			if mob.EntityID == 0 {
				continue
			}
			gotID, entries := ReadAttributes(c.T, data)
			if gotID != mob.EntityID {
				continue
			}
			if speed, ok := entries[protocol.AttributeMovementSpeed]; ok {
				mob.SpeedAttribute = speed.Base
			}
		}
		if mob.EntityID != 0 && mob.Health != 0 && mob.SpeedAttribute != 0 {
			seen = true
			break
		}
	}
	return mob, seen
}

func SeenMeta(mob SpawnedMob) bool {
	return mob.EntityID != 0 && mob.Health == 0
}

type mobRule struct {
	index, to int
	types     []int32
	kind      func(int32) bool
	set       func(*SpawnedMob, MetaEntry)
}

func kindNamed(names ...string) func(int32) bool {
	return func(id int32) bool {
		for _, name := range names {
			if want, _ := registry.EntityTypeID(name); id == int32(want) {
				return true
			}
		}
		return false
	}
}

func kindOf(ids ...int32) func(int32) bool {
	return func(id int32) bool { return slices.Contains(ids, id) }
}

func ignoreField(*SpawnedMob, MetaEntry) {}

var variantTypes = []int32{protocol.MetadataFrogVariant, protocol.MetadataCowVariant, protocol.MetadataPigVariant,
	protocol.MetadataChickenVariant, protocol.MetadataWolfVariant, protocol.MetadataCatVariant, protocol.MetadataZombieNautilusVariant}

var soundVariantTypes = []int32{protocol.MetadataCowSoundVariant, protocol.MetadataPigSoundVariant,
	protocol.MetadataChickenSoundVariant, protocol.MetadataWolfSoundVariant, protocol.MetadataCatSoundVariant}

var (
	byteType    = []int32{protocol.MetadataByte}
	boolType    = []int32{protocol.MetadataBoolean}
	varIntType  = []int32{protocol.MetadataVarInt}
	llamaKinds  = kindOf(protocol.EntityTypeLlama, protocol.EntityTypeTraderLlama)
	shulker     = kindNamed("minecraft:shulker")
	guardian    = kindNamed("minecraft:guardian", "minecraft:elder_guardian")
	cubeKinds   = kindOf(protocol.EntityTypeSlime, protocol.EntityTypeMagmaCube, protocol.EntityTypeSulfurCube)
	parrotKind  = kindNamed("minecraft:parrot")
	axolotlKind = kindNamed("minecraft:axolotl")
)

var mobRules = []mobRule{
	{protocol.MetadataIndexHorseFlags, 0, byteType, llamaKinds, ignoreField},
	{protocol.MetadataIndexChestedHorseChest, 0, boolType, llamaKinds, ignoreField},
	{protocol.MetadataIndexLlamaStrength, 0, varIntType, llamaKinds, func(m *SpawnedMob, e MetaEntry) { m.LlamaStrength, m.HasLlamaStrength = e.VarintVal, true }},
	{protocol.MetadataIndexLlamaVariant, 0, varIntType, llamaKinds, func(m *SpawnedMob, e MetaEntry) { m.LlamaVariant, m.HasLlamaVariant = e.VarintVal, true }},
	{protocol.MetadataIndexAir, 0, varIntType, nil, func(m *SpawnedMob, e MetaEntry) { m.Air = e.VarintVal }},
	{protocol.MetadataIndexDolphinGotFish, 0, boolType, kindNamed("minecraft:dolphin"), func(m *SpawnedMob, e MetaEntry) { m.DolphinGotFish = e.FlagVal }},
	{protocol.MetadataIndexDolphinMoistness, 0, varIntType, kindNamed("minecraft:dolphin"), func(m *SpawnedMob, e MetaEntry) { m.DolphinMoistness = e.VarintVal }},
	{protocol.MetadataIndexTamableFlags, 0, byteType, parrotKind, func(m *SpawnedMob, e MetaEntry) { m.TamableFlags = e.ByteVal }},
	{protocol.MetadataIndexTamableOwner, 0, []int32{protocol.MetadataOptionalLivingEntityReference}, parrotKind, ignoreField},
	{protocol.MetadataIndexParrotVariant, 0, varIntType, parrotKind, func(m *SpawnedMob, e MetaEntry) { m.Variant = e.VarintVal }},
	{protocol.MetadataIndexAxolotlVariant, 0, varIntType, axolotlKind, func(m *SpawnedMob, e MetaEntry) { m.Variant = e.VarintVal }},
	{protocol.MetadataIndexAxolotlPlayingDead, protocol.MetadataIndexAxolotlFromBucket, boolType, axolotlKind, ignoreField},
	{-1, 0, variantTypes, nil, func(m *SpawnedMob, e MetaEntry) { m.Variant = e.VarintVal }},
	{-1, 0, soundVariantTypes, nil, func(m *SpawnedMob, e MetaEntry) { m.SoundVariant = e.VarintVal }},
	{-1, 0, []int32{protocol.MetadataOptionalLivingEntityReference}, nil, func(m *SpawnedMob, e MetaEntry) {
		if e.FlagVal {
			m.Owner = e.UUIDVal
		}
	}},
	{protocol.MetadataIndexCatLying, 0, boolType, kindOf(protocol.EntityTypeCat), func(m *SpawnedMob, e MetaEntry) { m.CatLying = e.FlagVal }},
	{protocol.MetadataIndexCatRelaxing, 0, boolType, kindOf(protocol.EntityTypeCat), func(m *SpawnedMob, e MetaEntry) { m.CatRelaxing = e.FlagVal }},
	{protocol.MetadataIndexCatCollar, 0, varIntType, kindOf(protocol.EntityTypeCat), func(m *SpawnedMob, e MetaEntry) { m.CatCollar, m.HasCatCollar = uint8(e.VarintVal), true }},
	{protocol.MetadataIndexPandaUnhappyCounter, protocol.MetadataIndexPandaFlags, nil, kindNamed("minecraft:panda"), ignoreField},
	{protocol.MetadataIndexShulkerFace, 0, []int32{protocol.MetadataDirection}, shulker, func(m *SpawnedMob, e MetaEntry) { m.ShulkerFace = uint8(e.VarintVal) }},
	{protocol.MetadataIndexShulkerPeek, 0, byteType, shulker, func(m *SpawnedMob, e MetaEntry) { m.ShulkerPeek = e.ByteVal }},
	{protocol.MetadataIndexShulkerColor, 0, byteType, shulker, func(m *SpawnedMob, e MetaEntry) { m.ShulkerColor, m.ShulkerColorTold = e.ByteVal, true }},
	{protocol.MetadataIndexBlazeFlags, 0, byteType, kindNamed("minecraft:blaze"), func(m *SpawnedMob, e MetaEntry) { m.BlazeCharged = e.ByteVal&1 != 0 }},
	{protocol.MetadataIndexWitherTargetA, protocol.MetadataIndexWitherInvul, varIntType, kindNamed("minecraft:wither"), func(m *SpawnedMob, e MetaEntry) {
		if e.Index == protocol.MetadataIndexWitherInvul {
			m.WitherInvul = int(e.VarintVal)
		} else {
			m.WitherTargets[e.Index-protocol.MetadataIndexWitherTargetA] = e.VarintVal
		}
	}},
	{protocol.MetadataIndexGhastCharging, 0, boolType, kindNamed("minecraft:ghast"), func(m *SpawnedMob, e MetaEntry) { m.GhastCharging = e.FlagVal }},
	{protocol.MetadataIndexGuardianMoving, 0, boolType, guardian, func(m *SpawnedMob, e MetaEntry) { m.GuardianMoving = e.FlagVal }},
	{protocol.MetadataIndexGuardianTarget, 0, varIntType, guardian, func(m *SpawnedMob, e MetaEntry) { m.GuardianTarget = e.VarintVal }},
	{protocol.MetadataIndexCubeSize, 0, varIntType, cubeKinds, func(m *SpawnedMob, e MetaEntry) { m.CubeSize, m.HasCubeSize = e.VarintVal, true }},
	{protocol.MetadataIndexSalmonSize, 0, varIntType, nil, func(m *SpawnedMob, e MetaEntry) { m.SalmonSize, m.HasSalmonSize = e.VarintVal, true }},
	{protocol.MetadataIndexBeeFlags, 0, byteType, kindNamed("minecraft:bee"), func(m *SpawnedMob, e MetaEntry) { m.BeeFlags = e.ByteVal }},
	{protocol.MetadataIndexFishFromBucket, 0, boolType, kindNamed("minecraft:cod", "minecraft:salmon"), func(m *SpawnedMob, e MetaEntry) { m.FromBucket = e.FlagVal }},
	{protocol.MetadataIndexGoatScreaming, protocol.MetadataIndexGoatRightHorn, boolType, kindOf(protocol.EntityTypeGoat), func(m *SpawnedMob, e MetaEntry) {
		if m.GoatFlags == nil {
			m.GoatFlags = map[uint8]bool{}
		}
		m.GoatFlags[e.Index] = e.FlagVal
	}},
	{protocol.MetadataIndexSilent, 0, nil, nil, ignoreField},
	{protocol.MetadataIndexNoGravity, 0, boolType, nil, func(m *SpawnedMob, e MetaEntry) { m.NoGravity = e.FlagVal }},
	{protocol.MetadataIndexCustomName, 0, []int32{protocol.MetadataOptionalText}, nil, func(m *SpawnedMob, e MetaEntry) { m.Name = e.TextVal }},
	{protocol.MetadataIndexCustomNameVisible, 0, nil, nil, func(m *SpawnedMob, e MetaEntry) { m.NameVisible = e.FlagVal }},
	{protocol.MetadataIndexAgeLocked, 0, boolType, kindOf(protocol.EntityTypeCreeper), func(m *SpawnedMob, e MetaEntry) { m.Powered, m.HasPowered = e.FlagVal, true }},
	{protocol.MetadataIndexAgeLocked, 0, boolType, nil, func(m *SpawnedMob, e MetaEntry) { m.AgeLocked = e.FlagVal }},
	{protocol.MetadataIndexEntityFlags, 0, byteType, nil, func(m *SpawnedMob, e MetaEntry) { m.BaseFlags = e.ByteVal }},
	{protocol.MetadataIndexPose, 0, []int32{protocol.MetadataPose}, nil, func(m *SpawnedMob, e MetaEntry) { m.Pose = e.VarintVal }},
	{protocol.MetadataIndexMobFlags, 0, byteType, nil, func(m *SpawnedMob, e MetaEntry) { m.MobFlags = e.ByteVal }},
	{protocol.MetadataIndexLivingHealth, 0, []int32{protocol.MetadataFloat}, nil, func(m *SpawnedMob, e MetaEntry) { m.Health = e.FloatVal }},
	{protocol.MetadataIndexSheepColour, 0, varIntType, kindOf(protocol.EntityTypeFox), func(m *SpawnedMob, e MetaEntry) { m.FoxType, m.HasFoxType = uint8(e.VarintVal), true }},
	{protocol.MetadataIndexSheepColour, 0, varIntType, kindOf(protocol.EntityTypeRabbit), func(m *SpawnedMob, e MetaEntry) { m.RabbitType, m.HasRabbitType = e.VarintVal, true }},
	{protocol.MetadataIndexSheepColour, 0, varIntType, kindOf(protocol.EntityTypeGlowSquid), func(m *SpawnedMob, e MetaEntry) { m.GlowSquidDarkTicks, m.HasGlowSquidDarkTicks = e.VarintVal, true }},
	{protocol.MetadataIndexSheepColour, 0, varIntType, kindOf(protocol.EntityTypeMooshroom), func(m *SpawnedMob, e MetaEntry) { m.MooshroomVariant, m.HasMooshroomVariant = e.VarintVal, true }},
	{protocol.MetadataIndexSheepColour, 0, boolType, kindOf(protocol.EntityTypeOcelot), func(m *SpawnedMob, e MetaEntry) { m.Trusting = e.FlagVal }},
	{protocol.MetadataIndexSheepColour, 0, boolType, kindOf(protocol.EntityTypeCreeper), ignoreField},
	{protocol.MetadataIndexSheepColour, 0, byteType, kindOf(protocol.EntityTypeCat), func(m *SpawnedMob, e MetaEntry) { m.TamableFlags = e.ByteVal }},
	{protocol.MetadataIndexSheepColour, 0, byteType, nil, func(m *SpawnedMob, e MetaEntry) { m.SheepByte, m.HasSheepByte = e.ByteVal, true }},
	{protocol.MetadataIndexBaby, 0, byteType, nil, func(m *SpawnedMob, e MetaEntry) { m.GolemFlags, m.HasGolemFlags = e.ByteVal, true }},
	{protocol.MetadataIndexBaby, 0, []int32{protocol.MetadataWeatheringCopperState}, nil, func(m *SpawnedMob, e MetaEntry) { m.CopperWeather = int(e.VarintVal) }},
	{protocol.MetadataIndexBaby, 0, varIntType, kindOf(protocol.EntityTypeCreeper), ignoreField},
	{protocol.MetadataIndexBaby, 0, []int32{protocol.MetadataOptionalBlockState}, kindOf(protocol.EntityTypeEnderman), func(m *SpawnedMob, e MetaEntry) { m.Carried, m.HasCarried = e.VarintVal, true }},
	{protocol.MetadataIndexBaby, 0, boolType, nil, func(m *SpawnedMob, e MetaEntry) { m.Baby, m.HasBaby = e.FlagVal, true }},
	{protocol.MetadataIndexFoxFlags, 0, byteType, nil, func(m *SpawnedMob, e MetaEntry) { m.FoxFlags, m.HasFoxFlags = e.ByteVal, true }},
}

func (c *Client) ReadMobMetadataInto(mob *SpawnedMob, data []byte) {
	c.T.Helper()
	meta := protocol.NewReader(data)
	if got := meta.ReadVarInt(); got != mob.EntityID {
		c.T.Fatalf("mob metadata for entity %d, want %d", got, mob.EntityID)
	}
	fields, ok := ReadMetadata(meta)
	if !ok || meta.Remaining() != 0 {
		c.T.Fatalf("mob metadata did not decode: %v", meta.Err())
	}
	for _, e := range fields {
		if e.Index == protocol.MetadataIndexArmadilloState && (mob.TypeID == protocol.EntityTypeArmadillo || e.Typ == protocol.MetadataArmadilloState) {
			if mob.TypeID != protocol.EntityTypeArmadillo || e.Typ != protocol.MetadataArmadilloState {
				c.T.Fatalf("index %d of entity type %d has serializer %d, want an armadillo state on an armadillo only", e.Index, mob.TypeID, e.Typ)
			}
			mob.ArmadilloState, mob.HasArmadilloState = e.VarintVal, true
			continue
		}
		i := slices.IndexFunc(mobRules, func(r mobRule) bool {
			return (r.index < 0 || int(e.Index) >= r.index && int(e.Index) <= max(r.index, r.to)) &&
				(r.types == nil || slices.Contains(r.types, e.Typ)) && (r.kind == nil || r.kind(mob.TypeID))
		})
		if i < 0 {
			c.T.Fatalf("unexpected metadata field %d of type %d on entity type %d", e.Index, e.Typ, mob.TypeID)
		}
		mobRules[i].set(mob, e)
	}
}

func ReadOptionalText(t *testing.T, r *protocol.Reader) (nbt.Tag, *protocol.Reader) {
	t.Helper()
	tag, rest, ok := DecodeOptionalText(r)
	if !ok {
		t.Fatal("optional text component does not parse")
	}
	return tag, rest
}

func (c *Client) ExpectMobDamageEvent(victimID int32, damageType any, causeID int32) {
	c.T.Helper()
	r := protocol.NewReader(c.ExpectMobPacket(protocol.IDPlayDamageEvent))
	if got := r.ReadVarInt(); got != victimID {
		c.T.Errorf("damage landed on entity %d, want %d", got, victimID)
	}
	if got, want := r.ReadVarInt(), registry.MustID("minecraft:damage_type", fmt.Sprint(damageType)); got != want {
		c.T.Errorf("damage type ID = %d, want %d (%s)", got, want, damageType)
	}
	if got := r.ReadVarInt(); got != causeID {
		c.T.Errorf("damage cause ID = %d, want %d", got, causeID)
	}
	if got := r.ReadVarInt(); got != causeID {
		c.T.Errorf("damage direct ID = %d, want %d", got, causeID)
	}
	if got := r.ReadBool(); got {
		c.T.Error("damage event carries a position, which only /damage gives")
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("damage event: %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("damage event has %d bytes left over", r.Remaining())
	}
}

func (c *Client) UseOn(entityID int32) {
	c.T.Helper()
	c.useOn(entityID, false)
}

func (c *Client) UseOnSneaking(entityID int32) {
	c.T.Helper()
	c.useOn(entityID, true)
}

func (c *Client) useOn(entityID int32, sneak bool) {
	c.T.Helper()
	c.Send(protocol.IDPlayInteractIn, func(b *protocol.Buffer) {
		b.PutVarInt(entityID)
		b.PutVarInt(protocol.HandMain)
		b.PutLpVec3(0.1, 0.9, 0.2)
		b.PutBool(sneak)
	})
}

var movementNoise = Background.With(
	protocol.IDPlaySoundEffect, protocol.IDPlayHeadRotation, protocol.IDPlayUnloadChunk,
	protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment, protocol.IDPlayLevelParticles,
	protocol.IDPlaySetEntityMotion)

func (c *Client) ExpectMobMovement(srv *server.Server, n int) int32 {
	c.T.Helper()
	var got int32
	if !c.ReadTicks(srv, n, func(gotID int32, _ []byte) bool {
		switch gotID {
		case protocol.IDPlayEntityPosition, protocol.IDPlayEntityPositionRot,
			protocol.IDPlayEntityRotation, protocol.IDPlayTeleportEntity:
			got = gotID
			return true
		}
		if !movementNoise.Has(gotID) {
			c.T.Fatalf("unexpected packet 0x%02X while waiting for a movement", gotID)
		}
		return false
	}) {
		c.T.Fatalf("the mob did not move within %d ticks", n)
	}
	return got
}

type ItemDrop struct {
	EntityID int32
	X, Y, Z  float64
	Stack    protocol.ItemStack
}

func ParseItemSpawn(data []byte) ItemDrop {
	r := protocol.NewReader(data)
	var d ItemDrop
	d.EntityID = r.ReadVarInt()
	r.ReadUUID()
	if got := r.ReadVarInt(); got != protocol.EntityTypeItem {
		return ItemDrop{} // a mob's spawn is not a drop; its own readers handle those
	}
	d.X, d.Y, d.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
	return d
}

func (c *Client) SkipOrbSpawn(data []byte) {
	c.T.Helper()
	r := protocol.NewReader(data)
	r.ReadVarInt() // Entity ID
	r.ReadUUID()
	if got := r.ReadVarInt(); got != protocol.EntityTypeExperienceOrb {
		return
	}
	c.ExpectMobPacket(protocol.IDPlayEntityMetadata)
}

func (c *Client) ReadDropStack(d *ItemDrop) {
	c.T.Helper()
	var kept []PushedPacket
	defer func() { c.Unread(kept...) }()
	for gotID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		switch gotID {
		case protocol.IDPlayEntityMetadata:
			meta := protocol.NewReader(data)
			if got := meta.ReadVarInt(); got != d.EntityID {
				continue
			}
			fields, ok := ReadMetadata(meta)
			if !ok || len(fields) != 1 || fields[0].Index != protocol.MetadataIndexItemSlot || fields[0].Typ != protocol.MetadataSlot {
				c.T.Fatalf("drop metadata %+v, want the Item slot alone", fields)
			}
			d.Stack = fields[0].SlotVal
			return
		case protocol.IDPlaySpawnEntity:
			if ParseItemSpawn(data).EntityID != 0 {
				kept = append(kept, PushedPacket{Id: gotID, Data: data})
			}
		default:
			if mobBackground.Has(gotID) {
				continue
			}
			c.T.Fatalf("unexpected packet 0x%02X while waiting for a drop's metadata: % X", gotID, data)
		}
	}
	c.T.Fatalf("the drop's metadata did not arrive within %s", ExpectTimeout)
}

func (c *Client) CountSpawnsThroughJoin(id uuid.UUID) int {
	c.T.Helper()
	return c.CountSpawnsThroughJoinOf([]uuid.UUID{id})[id]
}

func SoundOf(data []byte) string {
	r := protocol.NewReader(data)
	sound := r.ReadVarInt()
	if sound == 0 {
		return r.ReadString(int32(64))
	}
	name, _ := SoundEventName(sound - 1)
	return name
}

func SheepDyeNameOf(colour uint8) string {
	names := []string{
		"white", "orange", "magenta", "light_blue",
		"yellow", "lime", "pink", "gray",
		"light_gray", "cyan", "purple", "blue",
		"brown", "green", "red", "black",
	}
	if int(colour) < len(names) {
		return names[colour]
	}
	return "not a dye"
}

const SkeletonTicks = 500

func BowTestConfig() *config.Config {
	cfg := config.Default()
	cfg.OnlineMode = false
	return cfg
}

func MustItem(name string) int32 {
	id, ok := registry.ItemID(name)
	if !ok {
		panic("the item registry has no " + name)
	}
	return id
}

func GiveBowAndArrows(srv *server.Server, name string) {
	srv.GiveSlot(name, 36, protocol.ItemStack{ItemID: MustItem("minecraft:bow"), Count: 1})
	srv.GiveSlot(name, 37, protocol.ItemStack{ItemID: MustItem("minecraft:arrow"), Count: 5})
}

func DrawBow(c *Client, yaw, pitch float32) {
	c.T.Helper()
	c.Send(protocol.IDPlayUseItem, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.HandMain)
		b.PutVarInt(1) // block change sequence, which a use does not ack
		b.PutF32(yaw)
		b.PutF32(pitch)
	})
	c.SettleKeeping()
}

func ReleaseBow(c *Client) {
	c.T.Helper()
	c.Send(protocol.IDPlayPlayerAction, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.PlayerActionReleaseUseItem)
		b.PutPosition(0, 0, 0)
		b.PutI8(0)
		b.PutVarInt(0)
	})
}

func HoldDraw(t *testing.T, srv *server.Server, name string, ticks int) {
	t.Helper()
	WaitFor(t, srv, 600, func() bool { return srv.BowTicks(name) >= 1 })
	WaitForTicks(t, srv, uint64(ticks)+5, func() bool { return srv.BowTicks(name) >= int32(ticks) })
}

type SpawnedArrow struct {
	EntityID   int32
	x, Y, z    float64
	Vx, Vy, Vz float64
	Yaw, Pitch float32
	OwnerID    int32
}

func ReadArrowSpawn(c *Client, data []byte) SpawnedArrow {
	c.T.Helper()
	r := protocol.NewReader(data)
	a := SpawnedArrow{}
	a.EntityID = r.ReadVarInt()
	if a.EntityID == 0 {
		c.T.Fatal("arrow spawn ID = 0, want a real entity ID")
	}
	if r.ReadUUID() == uuid.Nil {
		c.T.Error("arrow spawn UUID = nil, want the one it was spawned as")
	}
	if got := r.ReadVarInt(); got != protocol.EntityTypeArrow {
		c.T.Errorf("spawned entity type = %d, want %d (the arrow)", got, protocol.EntityTypeArrow)
	}
	a.x, a.Y, a.z = r.ReadF64(), r.ReadF64(), r.ReadF64()
	a.Vx, a.Vy, a.Vz = r.ReadLpVec3()
	a.Pitch = r.ReadAngle()
	a.Yaw = r.ReadAngle()
	r.ReadAngle() // head yaw, which a projectile does not carry
	a.OwnerID = r.ReadVarInt()
	if err := r.Err(); err != nil {
		c.T.Fatalf("spawn entity (arrow): %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("spawn entity (arrow) has %d bytes left over", r.Remaining())
	}
	return a
}

type ArrowMetadata struct {
	entityID int32
	Crit     bool
	InGround bool
	fire     bool
	Seen     bool
}

func ReadArrowMetadata(c *Client, data []byte) ArrowMetadata {
	c.T.Helper()
	r := protocol.NewReader(data)
	m := ArrowMetadata{entityID: r.ReadVarInt()}
	fields, ok := ReadMetadata(r)
	if !ok {
		c.T.Fatal("arrow metadata did not decode")
	}
	for _, e := range fields {
		index, fieldType := e.Index, e.Typ
		switch index {
		case protocol.MetadataIndexEntityFlags:
			if fieldType != protocol.MetadataByte {
				c.T.Fatalf("entity flags field type = %d, want %d (a byte)", fieldType, protocol.MetadataByte)
			}
			m.fire = e.ByteVal&protocol.EntityFlagOnFire != 0
			m.Seen = true
		case protocol.MetadataIndexArrowFlags:
			if fieldType != protocol.MetadataByte {
				c.T.Fatalf("arrow flags field type = %d, want %d (a byte)", fieldType, protocol.MetadataByte)
			}
			m.Crit = e.ByteVal&protocol.EntityFlagArrowCrit != 0
			m.Seen = true
		case protocol.MetadataIndexArrowInGround:
			if fieldType != protocol.MetadataBoolean {
				c.T.Fatalf("in-ground field type = %d, want %d (a boolean)", fieldType, protocol.MetadataBoolean)
			}
			m.InGround = e.FlagVal
			m.Seen = true
		default:
			c.T.Fatalf("unexpected arrow metadata field %d of type %d", index, fieldType)
		}
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("arrow metadata: %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("arrow metadata has %d bytes left over", r.Remaining())
	}
	return m
}

func AwaitArrow(srv *server.Server, c *Client) SpawnedArrow {
	c.T.Helper()
	var arrow SpawnedArrow
	if !c.ReadTicks(srv, SkeletonTicks, func(gotID int32, data []byte) bool {
		if gotID == protocol.IDPlaySpawnEntity {
			r := protocol.NewReader(data)
			r.ReadVarInt()
			r.ReadUUID()
			if r.ReadVarInt() == protocol.EntityTypeArrow {
				arrow = ReadArrowSpawn(c, data)
				return true
			}
		}
		return false
	}) {
		c.T.Fatal("no arrow came into the world")
	}
	return arrow
}

func ExpectArrowSpawn(srv *server.Server, c *Client) SpawnedArrow {
	c.T.Helper()
	return AwaitArrow(srv, c)
}

func ReadPickupItem(c *Client, data []byte) (collected, collector, count int32) {
	c.T.Helper()
	r := protocol.NewReader(data)
	collected, collector, count = r.ReadVarInt(), r.ReadVarInt(), r.ReadVarInt()
	if err := r.Err(); err != nil {
		c.T.Fatalf("take item entity: %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("take item entity has %d bytes left over", r.Remaining())
	}
	return collected, collector, count
}

type SkeletonSpawned struct {
	entityID       int32
	Health         float32
	SpeedAttribute float64
	BowInHand      bool
}

func (c *Client) ExpectSkeletonSpawn(wantID int32) SkeletonSpawned {
	c.T.Helper()
	s := SkeletonSpawned{}

	r := protocol.NewReader(c.ExpectMobPacket(protocol.IDPlaySpawnEntity))
	s.entityID = r.ReadVarInt()
	if s.entityID != wantID {
		c.T.Fatalf("spawned skeleton's entity ID = %d, want %d", s.entityID, wantID)
	}
	r.ReadUUID()
	if got := r.ReadVarInt(); got != protocol.EntityTypeSkeleton {
		c.T.Errorf("spawned entity type = %d, want %d (the skeleton)", got, protocol.EntityTypeSkeleton)
	}
	r.ReadF64()
	r.ReadF64()
	r.ReadF64()
	r.ReadLpVec3()
	r.ReadAngle()
	r.ReadAngle()
	r.ReadAngle()
	if got := r.ReadVarInt(); got != 0 {
		c.T.Errorf("skeleton spawn carries type data %d, want none", got)
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("spawn entity (skeleton): %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("spawn entity (skeleton) has %d bytes left over", r.Remaining())
	}

	meta := protocol.NewReader(c.ExpectMobPacket(protocol.IDPlayEntityMetadata))
	if got := meta.ReadVarInt(); got != s.entityID {
		c.T.Fatalf("skeleton metadata for entity %d, want %d", got, s.entityID)
	}
	fields, ok := ReadMetadata(meta)
	if !ok {
		c.T.Fatal("skeleton metadata did not decode")
	}
	for _, e := range fields {
		switch {
		case e.Index == protocol.MetadataIndexLivingHealth && e.Typ == protocol.MetadataFloat:
			s.Health = e.FloatVal
		case e.Index == protocol.MetadataIndexMobFlags && e.Typ == protocol.MetadataByte:
		default:
			c.T.Fatalf("unexpected skeleton metadata field %d of type %d", e.Index, e.Typ)
		}
	}
	if err := meta.Err(); err != nil {
		c.T.Fatalf("skeleton metadata: %v", err)
	}

	equipment := protocol.NewReader(c.ExpectNext(protocol.IDPlayEntityEquipment))
	if got := equipment.ReadVarInt(); got != s.entityID {
		c.T.Fatalf("skeleton equipment for entity %d, want %d", got, s.entityID)
	}
	for {
		raw := equipment.ReadU8()
		stack, _ := equipment.ReadSlot()
		if raw&0x7F == protocol.EquipMainHand && !stack.Empty() {
			if name, ok := registry.ItemName(stack.ItemID); ok && name == "minecraft:bow" {
				s.BowInHand = true
			}
		}
		if raw&0x80 == 0 {
			break
		}
	}
	if err := equipment.Err(); err != nil {
		c.T.Fatalf("skeleton equipment: %v", err)
	}
	if equipment.Remaining() != 0 {
		c.T.Errorf("skeleton equipment has %d bytes left over", equipment.Remaining())
	}

	attributes := protocol.NewReader(c.ExpectMobPacket(protocol.IDPlayUpdateAttributes))
	if got := attributes.ReadVarInt(); got != s.entityID {
		c.T.Fatalf("skeleton attributes for entity %d, want %d", got, s.entityID)
	}
	for range attributes.ReadVarInt() {
		id := attributes.ReadVarInt()
		value := attributes.ReadF64()
		for range attributes.ReadVarInt() {
			attributes.ReadUUID()
			attributes.ReadF64()
			attributes.ReadU8()
		}
		if id == protocol.AttributeMovementSpeed {
			s.SpeedAttribute = value
		}
	}
	if err := attributes.Err(); err != nil {
		c.T.Fatalf("skeleton attributes: %v", err)
	}
	if attributes.Remaining() != 0 {
		c.T.Errorf("skeleton attributes has %d bytes left over", attributes.Remaining())
	}
	return s
}

func EggPlayer(t *testing.T, gameMode, name, egg string, count int32) (*server.Server, *Client) {
	t.Helper()
	cfg := MobTestConfig()
	cfg.GameMode = gameMode
	srv, c := Join(t, cfg, name)
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	srv.GiveSlot(name, player.HotbarSlot, protocol.ItemStack{ItemID: MustItemID(t, egg), Count: count})
	return srv, c
}

func MustState(t *testing.T, name string, props map[string]string) uint16 {
	t.Helper()
	state, ok := registry.FindState(name, props)
	if !ok {
		t.Fatalf("no state %s %v", name, props)
	}
	return state
}

var blockEntityNoise = Background.Or(BlockChanges).With(
	protocol.IDPlayAckBlockChange, protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment,
	protocol.IDPlaySoundEffect, protocol.IDPlaySystemChat)

func (c *Client) AwaitBlockEntityData() (x, y, z int32, beType int32, data nbt.Compound) {
	c.T.Helper()
	for id, raw := range c.Packets(ExpectTimeout) {
		if blockEntityNoise.Has(id) {
			continue
		}
		switch id {
		case protocol.IDPlaySpawnEntity, protocol.IDPlayEntityMetadata:
			c.T.Fatalf("a mob's body (packet 0x%02X) while waiting for block entity data", id)
		case protocol.IDPlayBlockEntityData:
			r := protocol.NewReader(raw)
			x, y, z = r.ReadPosition()
			beType = r.ReadVarInt()
			tag, _, err := nbt.DecodeNetwork(r.Rest())
			if err != nil {
				c.T.Fatalf("decode block entity NBT: %v", err)
			}
			data, ok := tag.(nbt.Compound)
			if !ok {
				c.T.Fatalf("block entity NBT = %#v, want a compound", tag)
			}
			return x, y, z, beType, data
		}
	}
	c.T.Fatalf("block entity data never arrived within %s", ExpectTimeout)
	return 0, 0, 0, 0, nil
}

func SpawningTestConfig() *config.Config {
	cfg := config.Default()
	cfg.OnlineMode = false
	return cfg
}

const (
	Midnight = 18000
	Noon     = 6000
)

func AwaitSummonFeedback(t *testing.T, c *Client, entityType, name string) {
	t.Helper()
	var skipped []PushedPacket
	defer func() { c.Unread(skipped...) }()
	for packetID, data := range c.Packets(10 * time.Second) {
		if packetID == protocol.IDPlaySystemChat {
			CheckSummonFeedback(t, data, entityType, name)
			return
		}
		skipped = append(skipped, PushedPacket{Id: packetID, Data: data})
	}
	t.Fatal("no summon success line arrived")
}

func CheckSummonFeedback(t *testing.T, data []byte, entityType, want string) {
	t.Helper()
	network := append([]byte{data[0], 0, 0}, data[1:len(data)-1]...)
	_, tag, err := nbt.Decode(network)
	if err != nil {
		t.Fatalf("decode summon feedback: %v", err)
	}
	if data[len(data)-1] != 0 {
		t.Error("the summon feedback is an overlay message")
	}
	compound, ok := tag.(nbt.Compound)
	if !ok {
		t.Fatalf("summon feedback is a %s, want a compound", tag.Type())
	}
	if got, _ := nbt.Get[nbt.String](compound, "translate"); string(got) != "commands.summon.success" {
		t.Errorf("summon feedback translate = %q, want commands.summon.success", got)
	}
	with, ok := nbt.Get[nbt.List](compound, "with")
	if !ok || len(with.Items) != 1 {
		t.Fatalf("summon feedback with = %v, want one argument", with)
	}
	name, ok := with.Items[0].(nbt.Compound)
	if !ok {
		t.Fatalf("the summon feedback's argument is a %s, want a compound", with.Items[0].Type())
	}
	if got, _ := nbt.Get[nbt.String](name, "translate"); string(got) != want {
		t.Errorf("the summoned entity's name translate = %q, want %s", got, want)
	}
	insertion, _ := nbt.Get[nbt.String](name, "insertion")
	if _, err := uuid.Parse(string(insertion)); err != nil {
		t.Errorf("the summon feedback's insertion = %q, want a UUID", insertion)
	}
	hover, ok := nbt.Get[nbt.Compound](name, "hover_event")
	if !ok {
		t.Fatal("the summon feedback's display name carries no hover event")
	}
	if got, _ := nbt.Get[nbt.String](hover, "action"); string(got) != "show_entity" {
		t.Errorf("hover event action = %q, want show_entity", got)
	}
	if got, _ := nbt.Get[nbt.String](hover, "id"); string(got) != entityType {
		t.Errorf("hover event entity = %q, want %s", got, entityType)
	}
	if words, ok := nbt.Get[nbt.IntArray](hover, "uuid"); !ok || len(words) != 4 {
		t.Errorf("hover event uuid = %v, want four integers", words)
	}
}

type VariantSeen struct {
	EntityID int32
	typeID   int32
	Health   float32
	Speed    float64
	Meta     map[uint8][]int32
	Attrs    map[int32]float64
	MainHand protocol.ItemStack
	offHand  protocol.ItemStack
}

func (c *Client) WatchVariant(srv *server.Server, kind string) VariantSeen {
	c.T.Helper()
	want, ok := registry.EntityTypeID(kind)
	if !ok {
		c.T.Fatalf("the entity type registry has no %s", kind)
	}
	seen := VariantSeen{Meta: map[uint8][]int32{}, Attrs: map[int32]float64{}}
	done := c.ReadTicksSkipping(srv, HostileTicks, hostileTraffic.Has, func(id int32, data []byte) bool {
		r := protocol.NewReader(data)
		switch id {
		case protocol.IDPlaySpawnEntity:
			entityID := r.ReadVarInt()
			r.ReadUUID()
			if r.ReadVarInt() == want && seen.EntityID == 0 {
				seen.EntityID, seen.typeID = entityID, want
			}
		case protocol.IDPlayEntityMetadata:
			if r.ReadVarInt() != seen.EntityID || seen.EntityID == 0 {
				return false
			}
			c.ReadVariantMetadata(r, &seen)
		case protocol.IDPlayEntityEquipment:
			if r.ReadVarInt() != seen.EntityID || seen.EntityID == 0 {
				return false
			}
			for {
				slot := r.ReadU8()
				stack, ok := r.ReadSlot()
				if !ok {
					c.T.Fatalf("equipment slot: %v", r.Err())
				}
				switch slot &^ 0x80 {
				case protocol.EquipMainHand:
					seen.MainHand = stack
				case protocol.EquipOffHand:
					seen.offHand = stack
				}
				if slot&0x80 == 0 {
					break
				}
			}
		case protocol.IDPlayUpdateAttributes:
			if r.ReadVarInt() != seen.EntityID || seen.EntityID == 0 {
				return false
			}
			for n := r.ReadVarInt(); n > 0; n-- {
				attr, value := r.ReadVarInt(), r.ReadF64()
				for m := r.ReadVarInt(); m > 0; m-- {
					r.ReadString(32767)
					r.ReadF64()
					r.ReadVarInt()
				}
				seen.Attrs[attr] = value
			}
			seen.Speed = seen.Attrs[protocol.AttributeMovementSpeed]
			return true
		}
		return false
	})
	if !done {
		c.T.Fatalf("no %s was shown", kind)
	}
	return seen
}

func (c *Client) ReadVariantMetadata(r *protocol.Reader, seen *VariantSeen) {
	c.T.Helper()
	fields, ok := ReadMetadata(r)
	if !ok {
		c.T.Fatal("variant metadata did not decode")
	}
	for _, e := range fields {
		switch e.Typ {
		case protocol.MetadataFloat:
			if e.Index == protocol.MetadataIndexLivingHealth {
				seen.Health = e.FloatVal
			}
		case protocol.MetadataByte:
			seen.Meta[e.Index] = []int32{int32(e.ByteVal)}
		case protocol.MetadataBoolean:
			seen.Meta[e.Index] = []int32{0}
			if e.FlagVal {
				seen.Meta[e.Index][0] = 1
			}
		case protocol.MetadataVarInt, protocol.MetadataPose, protocol.MetadataHumanoidArm, protocol.MetadataOptionalBlockState:
			seen.Meta[e.Index] = []int32{e.VarintVal}
		case protocol.MetadataVillagerData:
			seen.Meta[e.Index] = e.Ints
		case protocol.MetadataOptionalPosition:
			seen.Meta[e.Index] = nil
			if e.FlagVal {
				seen.Meta[e.Index] = e.PosVal[:]
			}
		default:
			c.T.Fatalf("metadata field %d of type %d", e.Index, e.Typ)
		}
	}
}

func SoundIs(data []byte, name string) bool {
	id, ok := registry.SoundEventID(name)
	return ok && protocol.NewReader(data).ReadVarInt() == id+1
}

type DrownedSeen struct {
	Aggressive, Swimming, OnFire, Hurt, Pose bool
}

func (c *Client) WatchDrowned(srv *server.Server, id int32, n int, stop func(DrownedSeen) bool) DrownedSeen {
	c.T.Helper()
	var seen DrownedSeen
	c.ReadTicksSkipping(srv, n, HostileSkip, func(packetID int32, data []byte) bool {
		if packetID != protocol.IDPlayEntityMetadata {
			return false
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != id {
			return false
		}
		v := VariantSeen{Meta: map[uint8][]int32{}}
		c.ReadVariantMetadata(r, &v)
		if flags, ok := v.Meta[protocol.MetadataIndexMobFlags]; ok && flags[0]&protocol.EntityFlagAggressive != 0 {
			seen.Aggressive = true
		}
		if flags, ok := v.Meta[protocol.MetadataIndexEntityFlags]; ok && flags[0]&protocol.EntityFlagOnFire != 0 {
			seen.OnFire = true
		}
		if flags, ok := v.Meta[protocol.MetadataIndexEntityFlags]; ok && flags[0]&protocol.EntityFlagSwimming != 0 {
			seen.Swimming = true
		}
		if _, ok := v.Meta[protocol.MetadataIndexPose]; ok {
			seen.Pose = true
		}
		if v.Health != 0 && v.Health < 20 {
			seen.Hurt = true
		}
		return stop(seen)
	})
	return seen
}

func PlantChunkEntities(t *testing.T, level string, pos world.ChunkPos, entities ...nbt.Compound) {
	t.Helper()
	PlantChunkEntitiesAt(t, level, pos, 4903, entities...) // the DataVersion of a 26.2 save
}

func PlantChunkEntitiesAt(t *testing.T, level string, pos world.ChunkPos, dataVersion int32, entities ...nbt.Compound) {
	t.Helper()
	dir := OverworldEntities(level)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create entities dir: %v", err)
	}
	var compressed bytes.Buffer
	items := make([]nbt.Tag, len(entities))
	for i, compound := range entities {
		items[i] = compound
	}
	w := zlib.NewWriter(&compressed)
	if _, err := w.Write(MustEncodeNBT(t, nbt.Compound{
		"DataVersion": nbt.Int(dataVersion),
		"Position":    nbt.IntArray{int32(pos.X), int32(pos.Z)},
		"Entities":    nbt.List{Elem: nbt.TypeCompound, Items: items},
	})); err != nil {
		t.Fatalf("compress the planted entities: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close the zlib writer: %v", err)
	}
	payload := compressed.Bytes()
	raw := make([]byte, 8192, 8192+5+len(payload))
	entry := (int(pos.X&31) + int(pos.Z&31)*32) * 4
	binary.BigEndian.PutUint32(raw[entry:], uint32(2<<8|(len(payload)+1+4095)/4096))
	raw = append(raw, 0, 0, 0, 0)
	binary.BigEndian.PutUint32(raw[8192:], uint32(len(payload)+1))
	raw = append(raw, 2)
	raw = append(raw, payload...)
	if err := os.WriteFile(EntityRegionPath(level, pos), raw, 0o644); err != nil {
		t.Fatalf("write the planted entity region: %v", err)
	}
}

func MustEncodeNBT(t *testing.T, root nbt.Compound) []byte {
	t.Helper()
	encoded, err := nbt.Encode("", root)
	if err != nil {
		t.Fatalf("encode the planted entities: %v", err)
	}
	return encoded
}

const AmbientTicks = 1200
