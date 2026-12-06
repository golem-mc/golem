package servertest

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"os"
	"slices"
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

var BoatSkip = Background.Or(ChunkStream).With(
	protocol.IDPlayWorldEvent, protocol.IDPlaySoundEffect, protocol.IDPlayEntityAnimation,
	protocol.IDPlaySwingAnimation, protocol.IDPlayEntityEquipment, protocol.IDPlayContainerSlot,
	protocol.IDPlayPingResponse, protocol.IDPlaySetEntityMotion, protocol.IDPlayLevelParticles).Has

type BoatSpawn struct {
	EntityID   int32
	Uuid       string
	typeID     int32
	X, Y, Z    float64
	Vx, Vy, Vz float64
	yaw        float32
}

func AwaitBoatSpawn(c *Client, wantType int32) BoatSpawn {
	c.T.Helper()
	var got BoatSpawn
	if !c.Pump(ExpectTimeout, BoatSkip, func(id int32, data []byte) bool {
		if id != protocol.IDPlaySpawnEntity {
			return false
		}
		r := protocol.NewReader(data)
		got.EntityID = r.ReadVarInt()
		got.Uuid = r.ReadUUID().String()
		got.typeID = r.ReadVarInt()
		if got.typeID != wantType {
			return false // another body's arrival
		}
		got.X, got.Y, got.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
		got.Vx, got.Vy, got.Vz = r.ReadLpVec3()
		r.ReadAngle() // Pitch, which a boat does not turn
		got.yaw = float32(r.ReadAngle())
		r.ReadAngle() // head yaw, which a boat has none of
		if r.ReadVarInt() != 0 {
			c.T.Errorf("boat spawn carries type data %d, want none", r.ReadVarInt())
		}
		if err := r.Err(); err != nil {
			c.T.Fatalf("spawn entity (boat): %v", err)
		}
		if r.Remaining() != 0 {
			c.T.Errorf("spawn entity (boat) has %d bytes left over", r.Remaining())
		}
		return true
	}) {
		c.T.Fatalf("no boat spawn arrived within %s", 20*time.Second)
	}
	return got
}

func ReadPassengers(c *Client, data []byte) (int32, []int32) {
	c.T.Helper()
	r := protocol.NewReader(data)
	vehicle := r.ReadVarInt()
	count := r.ReadVarInt()
	riders := make([]int32, count)
	for i := range riders {
		riders[i] = r.ReadVarInt()
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("set passengers: %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("set passengers has %d bytes left over", r.Remaining())
	}
	return vehicle, riders
}

func AwaitPassengersFor(c *Client, vehicleID int32) []int32 {
	c.T.Helper()
	var riders []int32
	if !c.Pump(ExpectTimeout, BoatSkip, func(id int32, data []byte) bool {
		if id != protocol.IDPlaySetPassengers {
			return false
		}
		vehicle, got := ReadPassengers(c, data)
		if vehicle != vehicleID {
			return false // another body's passengers
		}
		riders = got
		return true
	}) {
		c.T.Fatalf("no set-passengers packet for %d arrived within %s", vehicleID, 20*time.Second)
	}
	return riders
}

func AwaitBoatMetadata(c *Client, boatID int32) map[int32]any {
	c.T.Helper()
	var fields map[int32]any
	if !c.Pump(ExpectTimeout, BoatSkip, func(id int32, data []byte) bool {
		if id != protocol.IDPlayEntityMetadata {
			return false
		}
		m, ok := MetadataFor(c.T, data, boatID)
		if !ok {
			return false // another body's state, read past
		}
		fields = map[int32]any{}
		for _, e := range m {
			switch e.Typ {
			case protocol.MetadataVarInt, protocol.MetadataHumanoidArm:
				fields[int32(e.Index)] = e.VarintVal
			case protocol.MetadataFloat:
				fields[int32(e.Index)] = e.FloatVal
			case protocol.MetadataBoolean:
				fields[int32(e.Index)] = e.FlagVal
			default:
				c.T.Fatalf("unexpected boat metadata field %d of type %d", e.Index, e.Typ)
			}
		}
		return true
	}) {
		c.T.Fatalf("no boat metadata for %d arrived within %s", boatID, 20*time.Second)
	}
	return fields
}

func BoatPlayer(t *testing.T, gameMode, name string, count int32) (*server.Server, *Client, func() *Client) {
	t.Helper()
	cfg := BlockTestConfig()
	cfg.GameMode = gameMode
	srv, connect := Start(t, cfg)
	c := connect().Join(name)
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	if count > 0 {
		srv.GiveSlot(name, player.HotbarSlot, protocol.ItemStack{ItemID: MustItemID(t, "minecraft:oak_boat"), Count: count})
	}
	return srv, c, connect
}

func (c *Client) UseBoatItem(yaw, pitch float32) {
	c.T.Helper()
	c.Send(protocol.IDPlayUseItem, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.HandMain)
		b.PutVarInt(1) // sequence
		b.PutF32(yaw)
		b.PutF32(pitch)
	})
}

func Abs64(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func ItemCountOf(items []server.TestItem, name string) int32 {
	var n int32
	for _, it := range items {
		if it.Item == name {
			n += it.Count
		}
	}
	return n
}

func (c *Client) AwaitBoatsThroughJoin(want map[int32]string) map[string]CapturedEntity {
	c.T.Helper()
	got := map[string]CapturedEntity{}
	keep := func(packetID int32, data []byte) {
		if packetID != protocol.IDPlaySpawnEntity {
			return
		}
		r := protocol.NewReader(data)
		entityID := r.ReadVarInt()
		identity := r.ReadUUID()
		typ := r.ReadVarInt()
		label, wanted := want[typ]
		if !wanted {
			return
		}
		if _, already := got[label]; already {
			return
		}
		e := CapturedEntity{EntityID: entityID, Uuid: identity}
		e.X, e.Y, e.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
		if err := r.Err(); err != nil {
			c.T.Fatalf("spawn entity: %v", err)
		}
		got[label] = e
	}
	for packetID, data := range c.Packets(JoinTimeout) {
		c.T.Helper()
		switch packetID {
		case protocol.IDPlayChunkBatchFinished:
			c.CaptureWindow(12*time.Second, keep, func() bool {
				return len(got) == len(want)
			})
			c.MarkLoaded()
			return got
		default:
			keep(packetID, data)
		}
	}
	c.T.Fatalf("the join did not finish within %s", JoinTimeout)
	return nil
}

func CartRails(t *testing.T, srv *server.Server, west, east int32) {
	t.Helper()
	for x := west; x <= east; x++ {
		if !srv.SetBlock(x, 64, 1, MustState(t, "minecraft:rail",
			map[string]string{"shape": "east_west"})) {
			t.Fatalf("the rail at (%d, 64, 1) did not stand", x)
		}
	}
}

func CartMinecartType(t *testing.T) int32 {
	t.Helper()
	id, ok := registry.EntityTypeID("minecraft:minecart")
	if !ok {
		t.Fatal("the registry has no minecart type")
	}
	return id
}

func RegistryItemID(name string) int32 {
	id, ok := registry.ItemID(name)
	if !ok {
		panic("the item registry carries no " + name)
	}
	return id
}

func StandsStanding(srv *server.Server) int {
	return srv.ArmorStandCount()
}

type StandSpawn struct {
	EntityID   int32
	Identity   uuid.UUID
	X, Y, Z    float64
	Yaw        float32
	Flags      uint8
	Name       nbt.Tag
	NameShown  bool
	Health     float32
	HasHealth  bool
	NoGravity  bool
	StandFlags uint8
	Pose       map[uint8][3]float32
	Equipment  []EquipmentEntry
}

func (c *Client) ExpectArmorStandSpawn() StandSpawn {
	c.T.Helper()
	spawn := StandSpawn{Pose: map[uint8][3]float32{}}
	data := c.ExpectMobPacket(protocol.IDPlaySpawnEntity)
	r := protocol.NewReader(data)
	spawn.EntityID = r.ReadVarInt()
	if spawn.EntityID == 0 {
		c.T.Fatal("armor stand spawn ID = 0, want a real entity ID")
	}
	spawn.Identity = r.ReadUUID()
	if spawn.Identity == uuid.Nil {
		c.T.Error("armor stand spawn UUID = nil, want the one it was spawned as")
	}
	if got := r.ReadVarInt(); got != protocol.EntityTypeArmorStand {
		c.T.Fatalf("spawned entity type = %d, want %d (armor_stand)", got, protocol.EntityTypeArmorStand)
	}
	spawn.X, spawn.Y, spawn.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
	r.ReadLpVec3() // velocity, of which a stand standing still has none
	r.ReadAngle()  // Pitch, of which a stand has none
	spawn.Yaw = r.ReadAngle()
	r.ReadAngle() // head yaw, which is the body's
	if got := r.ReadVarInt(); got != 0 {
		c.T.Errorf("armor stand spawn carries type data %d, want none", got)
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("spawn entity (armor stand): %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("spawn entity (armor stand) has %d bytes left over", r.Remaining())
	}

	data = c.ExpectMobPacket(protocol.IDPlayEntityMetadata)
	r = protocol.NewReader(data)
	if got := r.ReadVarInt(); got != spawn.EntityID {
		c.T.Fatalf("armor stand metadata for entity %d, want %d", got, spawn.EntityID)
	}
	for r.Err() == nil {
		index := r.ReadU8()
		if index == protocol.MetadataEnd {
			break
		}
		fieldType := r.ReadVarInt()
		switch {
		case index == protocol.MetadataIndexEntityFlags && fieldType == protocol.MetadataByte:
			spawn.Flags = r.ReadU8()
		case index == protocol.MetadataIndexLivingHealth && fieldType == protocol.MetadataFloat:
			spawn.Health, spawn.HasHealth = r.ReadF32(), true
		case index == protocol.MetadataIndexNoGravity && fieldType == protocol.MetadataBoolean:
			spawn.NoGravity = r.ReadBool()
		case index == protocol.MetadataIndexArmorStandFlags && fieldType == protocol.MetadataByte:
			spawn.StandFlags = r.ReadU8()
		case index == protocol.MetadataIndexCustomName && fieldType == protocol.MetadataOptionalText:
			spawn.Name, r = ReadOptionalText(c.T, r)
		case index == protocol.MetadataIndexCustomNameVisible && fieldType == protocol.MetadataBoolean:
			spawn.NameShown = r.ReadBool()
		case fieldType == protocol.MetadataRotations:
			spawn.Pose[index] = [3]float32{r.ReadF32(), r.ReadF32(), r.ReadF32()}
		default:
			c.T.Fatalf("armor stand metadata carries field %d of type %d, which a stand does not",
				index, fieldType)
		}
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("armor stand metadata: %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("armor stand metadata has %d bytes left over", r.Remaining())
	}
	spawn.Equipment = c.ExpectEquipment(spawn.EntityID)
	return spawn
}

func (c *Client) InteractAt(entityID int32, hand int32, ox, oy, oz float64) {
	c.T.Helper()
	c.Send(protocol.IDPlayInteractIn, func(b *protocol.Buffer) {
		b.PutVarInt(entityID)
		b.PutVarInt(hand)
		b.PutLpVec3(ox, oy, oz)
		b.PutBool(false) // the sneak key, which no stand asks after
	})
}

func (c *Client) ExpectRemoval(entityID int32) {
	c.T.Helper()
	data := c.ExpectPlay(protocol.IDPlayRemoveEntities)
	r := protocol.NewReader(data)
	if got := r.ReadVarInt(); got != 1 {
		c.T.Fatalf("removed entities = %d, want 1", got)
	}
	if got := r.ReadVarInt(); got != entityID {
		c.T.Errorf("removed entity = %d, want %d", got, entityID)
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("remove entities: %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("remove entities has %d bytes left over", r.Remaining())
	}
}

func (c *Client) ExpectArmorStandSound(name string, category int32, volume, pitch float32, x, y, z float64) {
	c.T.Helper()
	r := protocol.NewReader(c.ExpectPlay(protocol.IDPlaySoundEffect))
	if id, ok := registry.SoundEventID(name); !ok || r.ReadVarInt() != id+1 {
		c.T.Errorf("the sound was not %s", name)
		return
	}
	if got := r.ReadVarInt(); got != category {
		c.T.Errorf("armor stand sound category = %d, want %d", got, category)
	}
	if sx, sy, sz := r.ReadI32(), r.ReadI32(), r.ReadI32(); sx != int32(x*8) || sy != int32(y*8) || sz != int32(z*8) {
		c.T.Errorf("armor stand sound at (%d, %d, %d) eighths, want (%v, %v, %v)",
			sx, sy, sz, x, y, z)
	}
	if v, p := r.ReadF32(), r.ReadF32(); v != volume || p != pitch {
		c.T.Errorf("armor stand sound at volume %v pitch %v, want %v and %v", v, p, volume, pitch)
	}
}

func (c *Client) ReadSwapAnswer(standID int32, slotOnStand int32) (slot int16, held, onStand protocol.ItemStack) {
	c.T.Helper()
	var haveSlot, haveEquip bool
	for packetID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		switch packetID {
		case protocol.IDPlayContainerSlot:
			r := protocol.NewReader(data)
			r.ReadVarInt() // Window ID, the player's own
			r.ReadVarInt() // State ID
			slot = r.ReadI16()
			held, _ = r.ReadSlot()
			if err := r.Err(); err != nil {
				c.T.Fatalf("set container slot: %v", err)
			}
			haveSlot = true
		case protocol.IDPlayEntityEquipment:
			r := protocol.NewReader(data)
			if got := r.ReadVarInt(); got != standID {
				continue // another body's equipment
			}
			for {
				raw := r.ReadU8()
				stack, _ := r.ReadSlot()
				if raw&0x7F == uint8(slotOnStand) {
					onStand = stack
				}
				if raw&0x80 == 0 {
					break
				}
			}
			haveEquip = true
		default:
			if !swapBackground.Has(packetID) {
				c.T.Fatalf("unexpected packet 0x%02X in a swap's answer: % X", packetID, data)
			}
		}
		if haveSlot && haveEquip {
			return slot, held, onStand
		}
	}
	c.T.Fatalf("a swap's answer never came within %s", ExpectTimeout)
	return 0, protocol.ItemStack{}, protocol.ItemStack{}
}

var swapBackground = Background.With(
	protocol.IDPlaySetHealth, protocol.IDPlayUpdateAttributes, protocol.IDPlaySystemChat,
	protocol.IDPlayBlockUpdate, protocol.IDPlayEntityAnimation, protocol.IDPlaySwingAnimation,
	protocol.IDPlaySoundEffect, protocol.IDPlayTeleportEntity)

type MetaEntry struct {
	Index     uint8
	Typ       int32
	ByteVal   uint8
	VarintVal int32
	LongVal   int64
	FlagVal   bool
	FloatVal  float32
	SlotVal   protocol.ItemStack
	TextVal   nbt.Tag
	StringVal string
	RotVal    [3]float32
	Particles [][2]int32
	VecVal    []float32
	UUIDVal   uuid.UUID
	PosVal    [3]int32
	Ints      []int32
}

func DecodeOptionalText(r *protocol.Reader) (nbt.Tag, *protocol.Reader, bool) {
	if !r.ReadBool() {
		return nil, r, true
	}
	return decodeText(r)
}

func decodeText(r *protocol.Reader) (nbt.Tag, *protocol.Reader, bool) {
	rest := r.Rest()
	tag, n, err := nbt.DecodeNetwork(rest)
	if err != nil {
		return nil, nil, false
	}
	return tag, protocol.NewReader(rest[n:]), true
}

func ReadMetadata(r *protocol.Reader) (Metadata, bool) {
	var entries Metadata
	for r.Err() == nil {
		index := r.ReadU8()
		if index == protocol.MetadataEnd {
			break
		}
		typ := r.ReadVarInt()
		e := MetaEntry{Index: index, Typ: typ}
		switch typ {
		case protocol.MetadataByte:
			e.ByteVal = r.ReadU8()
		case protocol.MetadataVarInt, protocol.MetadataPose, protocol.MetadataArmadilloState,
			protocol.MetadataCowVariant, protocol.MetadataCowSoundVariant,
			protocol.MetadataPigVariant, protocol.MetadataPigSoundVariant,
			protocol.MetadataChickenVariant, protocol.MetadataChickenSoundVariant,
			protocol.MetadataDirection, protocol.MetadataPaintingVariant, protocol.MetadataBlockState, protocol.MetadataHumanoidArm,
			protocol.MetadataOptionalVarInt, protocol.MetadataOptionalBlockState, protocol.MetadataZombieNautilusVariant,
			protocol.MetadataCopperGolemState, protocol.MetadataWeatheringCopperState, protocol.MetadataSnifferState,
			protocol.MetadataDyeColor:
			e.VarintVal = r.ReadVarInt()
		case protocol.MetadataVillagerData:
			e.Ints = []int32{r.ReadVarInt(), r.ReadVarInt(), r.ReadVarInt()}
		case protocol.MetadataBlockPos:
			r.ReadPosition()
		case protocol.MetadataOptionalLivingEntityReference:
			if e.FlagVal = r.ReadBool(); e.FlagVal {
				e.UUIDVal = r.ReadUUID()
			}
		case protocol.MetadataVarLong:
			e.LongVal = r.ReadVarLong()
		case protocol.MetadataOptionalText:
			tag, rest, ok := DecodeOptionalText(r)
			if !ok {
				return entries, false
			}
			e.TextVal, r = tag, rest
		case protocol.MetadataResolvableProfile:
			if !protocol.SkipProfile(r) {
				return entries, false
			}
		case protocol.MetadataString:
			e.StringVal = r.ReadString(32767)
		case protocol.MetadataText:
			tag, rest, ok := decodeText(r)
			if !ok {
				return entries, false
			}
			e.TextVal, r = tag, rest
		case protocol.MetadataBoolean:
			e.FlagVal = r.ReadBool()
		case protocol.MetadataSlot:
			e.SlotVal, _ = r.ReadSlot()
		case protocol.MetadataFloat:
			e.FloatVal = r.ReadF32()
		case protocol.MetadataOptionalPosition:
			if e.FlagVal = r.ReadBool(); e.FlagVal {
				e.PosVal[0], e.PosVal[1], e.PosVal[2] = r.ReadPosition()
			}
		case protocol.MetadataParticles:
			for range r.ReadVarInt() {
				p := [2]int32{r.ReadVarInt(), 0}
				if p[0] == protocol.ParticleEntityEffect {
					p[1] = r.ReadI32()
				}
				e.Particles = append(e.Particles, p)
			}
		case protocol.MetadataParticle:
			particle := r.ReadVarInt()
			dragon, _, _ := registry.ParticleID("minecraft:dragon_breath")
			e.Particles = [][2]int32{{particle, 0}}
			switch particle {
			case protocol.ParticleEntityEffect:
				e.Particles[0][1] = r.ReadI32()
			case dragon:
				r.ReadF32()
			default:
				return entries, false
			}
		case protocol.MetadataVector3:
			for range 3 {
				e.VecVal = append(e.VecVal, r.ReadF32())
			}
		case protocol.MetadataQuaternion:
			for range 4 {
				e.VecVal = append(e.VecVal, r.ReadF32())
			}
		case protocol.MetadataRotations:
			e.RotVal = [3]float32{r.ReadF32(), r.ReadF32(), r.ReadF32()}
		default:
			if !IsVariantMetadata(typ) {
				return entries, false
			}
			e.VarintVal = r.ReadVarInt()
		}
		entries = append(entries, e)
	}
	return entries, r.Err() == nil
}

type Metadata []MetaEntry

func (m Metadata) Only(t testing.TB, indices ...uint8) {
	t.Helper()
	for _, e := range m {
		if !slices.Contains(indices, e.Index) {
			t.Fatalf("unexpected metadata field %d of type %d", e.Index, e.Typ)
		}
	}
}

func MetadataFor(t testing.TB, data []byte, entityID int32) (Metadata, bool) {
	t.Helper()
	r := protocol.NewReader(data)
	if r.ReadVarInt() != entityID {
		return nil, false
	}
	m, ok := ReadMetadata(r)
	if !ok {
		t.Fatalf("metadata for entity %d did not decode", entityID)
	}
	return m, true
}

func MetaOf(entries []MetaEntry, index uint8) *MetaEntry {
	for i := range entries {
		if entries[i].Index == index {
			return &entries[i]
		}
	}
	return nil
}

type CapturedEntity struct {
	EntityID   int32
	Uuid       uuid.UUID
	X, Y, Z    float64
	Vx, Vy, Vz float64
	Meta       []MetaEntry
	MetaBad    bool
	Data       int32
	Yaw        float32
}

func (c *Client) AwaitSpawn(wantType int32) CapturedEntity {
	c.T.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		switch packetID {
		case protocol.IDPlaySpawnEntity:
			r := protocol.NewReader(data)
			e := CapturedEntity{EntityID: r.ReadVarInt(), Uuid: r.ReadUUID()}
			if got := r.ReadVarInt(); got != wantType {
				continue // another body's arrival
			}
			e.X, e.Y, e.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
			e.Vx, e.Vy, e.Vz = r.ReadLpVec3()
			r.ReadAngle() // Pitch
			e.Yaw = r.ReadAngle()
			r.ReadAngle() // head yaw
			e.Data = r.ReadVarInt()
			if err := r.Err(); err != nil {
				c.T.Fatalf("spawn entity: %v", err)
			}
			if r.Remaining() != 0 {
				c.T.Errorf("spawn entity has %d bytes left over", r.Remaining())
			}
			return e
		}
	}
	c.T.Fatalf("no spawn of type %d arrived within %s", wantType, ExpectTimeout)
	return CapturedEntity{}
}

func (c *Client) AwaitMetadataFor(entityID int32) []MetaEntry {
	c.T.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		switch packetID {
		case protocol.IDPlayEntityMetadata:
			r := protocol.NewReader(data)
			if got := r.ReadVarInt(); got != entityID {
				continue // another body's state
			}
			entries, ok := ReadMetadata(r)
			if !ok {
				c.T.Fatalf("metadata for entity %d carries a field this reader does not know", entityID)
			}
			if err := r.Err(); err != nil {
				c.T.Fatalf("entity metadata: %v", err)
			}
			return entries
		}
	}
	c.T.Fatalf("no metadata for entity %d arrived within %s", entityID, ExpectTimeout)
	return nil
}

func (c *Client) JoinCapturing(name string, want map[int32]string) map[string]CapturedEntity {
	c.T.Helper()
	got := map[string]CapturedEntity{}
	seen := map[int32]bool{}
	wantAll := func() bool {
		for _, label := range want {
			e, ok := got[label]
			if !ok || (len(e.Meta) == 0 && !e.MetaBad) {
				return false
			}
		}
		return true
	}
	keep := func(packetID int32, data []byte) {
		switch packetID {
		case protocol.IDPlaySpawnEntity:
			r := protocol.NewReader(data)
			entityID := r.ReadVarInt()
			identity := r.ReadUUID()
			typ := r.ReadVarInt()
			label, wanted := want[typ]
			if !wanted || seen[typ] {
				return
			}
			seen[typ] = true
			e := CapturedEntity{EntityID: entityID, Uuid: identity}
			e.X, e.Y, e.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
			r.ReadLpVec3() // velocity
			r.ReadAngle()  // Pitch
			r.ReadAngle()  // Yaw
			r.ReadAngle()  // head yaw
			r.ReadVarInt() // type-specific data
			if err := r.Err(); err != nil {
				c.T.Fatalf("spawn entity: %v", err)
			}
			got[label] = e
		case protocol.IDPlayEntityMetadata:
			r := protocol.NewReader(data)
			entityID := r.ReadVarInt()
			for label, e := range got {
				if e.EntityID != entityID || len(e.Meta) > 0 || e.MetaBad {
					continue
				}
				entries, ok := ReadMetadata(r)
				if !ok {
					e.MetaBad = true
				}
				e.Meta = entries
				got[label] = e
			}
		}
	}
	for packetID, data := range c.Packets(JoinTimeout) {
		c.T.Helper()
		switch packetID {
		case protocol.IDPlayChunkBatchFinished:
			if wantAll() {
				c.MarkLoaded()
				return got
			}
			c.CaptureWindow(12*time.Second, keep, wantAll)
			c.MarkLoaded()
			return got
		default:
			keep(packetID, data)
		}
	}
	c.T.Fatalf("the join did not finish within %s", JoinTimeout)
	return nil
}

func (c *Client) CaptureWindow(window time.Duration, keep func(int32, []byte), done func() bool) {
	c.T.Helper()
	var kept []PushedPacket
	for packetID, data := range c.Packets(window) {
		keep(packetID, data)
		if packetID != protocol.IDPlaySpawnEntity && packetID != protocol.IDPlayEntityMetadata {
			kept = append(kept, PushedPacket{Id: packetID, Data: data})
		}
		if done() {
			break
		}
	}
	c.Unread(kept...)
}

func EntityChunkStored(t *testing.T, level string, pos world.ChunkPos) bool {
	t.Helper()
	path := EntityRegionPath(level, pos)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read entity region %s: %v", path, err)
	}
	index := (int(pos.X&31) + int(pos.Z&31)*32) * 4
	return binary.BigEndian.Uint32(raw[index:])>>8 != 0
}

func ReadChunkEntities(t *testing.T, level string, pos world.ChunkPos) []nbt.Compound {
	t.Helper()
	path := EntityRegionPath(level, pos)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read entity region %s: %v", path, err)
	}
	index := (int(pos.X&31) + int(pos.Z&31)*32) * 4
	offset := binary.BigEndian.Uint32(raw[index:]) >> 8
	if offset == 0 {
		t.Fatalf("entity region %s holds no chunk (%d,%d)", path, pos.X, pos.Z)
	}
	start := int(offset) * 4096
	size := int(binary.BigEndian.Uint32(raw[start : start+4]))
	if raw[start+4] != 2 {
		t.Fatalf("entity region %s chunk (%d,%d) is compressed %d, want zlib",
			path, pos.X, pos.Z, raw[start+4])
	}
	zr, err := zlib.NewReader(bytes.NewReader(raw[start+5 : start+4+size]))
	if err != nil {
		t.Fatalf("decompress entities of chunk (%d,%d): %v", pos.X, pos.Z, err)
	}
	data, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("read entities of chunk (%d,%d): %v", pos.X, pos.Z, err)
	}
	_, tag, err := nbt.Decode(data)
	if err != nil {
		t.Fatalf("parse entities of chunk (%d,%d): %v", pos.X, pos.Z, err)
	}
	root, ok := tag.(nbt.Compound)
	if !ok {
		t.Fatalf("entities of chunk (%d,%d) root is a %s, want a compound", pos.X, pos.Z, tag.Type())
	}
	entities, ok := nbt.Get[nbt.List](root, "Entities")
	if !ok {
		return nil
	}
	var compounds []nbt.Compound
	for _, item := range entities.Items {
		if compound, ok := item.(nbt.Compound); ok {
			compounds = append(compounds, compound)
		}
	}
	return compounds
}

func EntityFileIs(t *testing.T, level string, pos world.ChunkPos, id string, check func(nbt.Compound)) {
	t.Helper()
	for _, compound := range ReadChunkEntities(t, level, pos) {
		if kind, _ := nbt.Get[nbt.String](compound, "id"); string(kind) == id {
			check(compound)
			return
		}
	}
	t.Fatalf("the entity file of chunk (%d,%d) holds no %s", pos.X, pos.Z, id)
}

func ExpectUUID(t *testing.T, got, want uuid.UUID, what string) {
	t.Helper()
	if got == uuid.Nil {
		t.Errorf("the %s spawned with no UUID", what)
	}
	if got != want {
		t.Errorf("the %s came back as %s, want the one that left (%s)", what, got, want)
	}
}

func CapturedOr(t *testing.T, c *Client, shown map[string]CapturedEntity, label string, typeID int32) CapturedEntity {
	t.Helper()
	if e, ok := shown[label]; ok {
		return e
	}
	e := c.AwaitSpawn(typeID)
	e.Meta = c.AwaitMetadataFor(e.EntityID)
	return e
}

func UuidWords(id uuid.UUID) nbt.IntArray {
	return nbt.IntArray{
		int32(binary.BigEndian.Uint32(id[0:4])),
		int32(binary.BigEndian.Uint32(id[4:8])),
		int32(binary.BigEndian.Uint32(id[8:12])),
		int32(binary.BigEndian.Uint32(id[12:16])),
	}
}

func (c *Client) CountSpawnsThroughJoinOf(ids []uuid.UUID) map[uuid.UUID]int {
	c.T.Helper()
	wanted := map[uuid.UUID]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	byEntity := map[int32]uuid.UUID{}
	alive := map[uuid.UUID]int{}
	most := map[uuid.UUID]int{}
	for _, id := range ids {
		most[id] = 0
	}
	count := func(packetID int32, data []byte) {
		r := protocol.NewReader(data)
		switch packetID {
		case protocol.IDPlaySpawnEntity:
			entityID := r.ReadVarInt()
			id := r.ReadUUID()
			if !wanted[id] {
				return
			}
			byEntity[entityID] = id
			alive[id]++
			most[id] = max(most[id], alive[id])
		case protocol.IDPlayRemoveEntities:
			for n := r.ReadVarInt(); n > 0 && r.Err() == nil; n-- {
				id, ok := byEntity[r.ReadVarInt()]
				if !ok {
					continue
				}
				if alive[id] > 0 {
					alive[id]--
				}
			}
		}
	}
	c.ReadJoin(count)
	for packetID, data := range c.Packets(2 * time.Second) {
		count(packetID, data)
	}
	return most
}

func LightPortal(t *testing.T, srv *server.Server, c *Client) {
	t.Helper()
	BuildFrame(t, srv)
	Flint(t, c)
	c.PlaceBlock(PortalInnerX0, PortalFloorY-1, PortalInnerZ, protocol.FaceTop)
	c.Settle()
}

func GreenTagText(tags ...string) protocol.Text {
	if len(tags) == 1 {
		return protocol.Text{Text: tags[0], Color: "green"}
	}
	extra := make([]protocol.Text, 0, len(tags)*2-1)
	for i, tag := range tags {
		if i > 0 {
			extra = append(extra, protocol.Text{Text: ", ", Color: protocol.ColorGray})
		}
		extra = append(extra, protocol.Text{Text: tag, Color: "green"})
	}
	return protocol.Text{Extra: extra}
}

func TagCountText(n int) protocol.Text {
	count := int64(n)
	return protocol.Text{Number: &count}
}

func (c *Client) ExpectTagRefusal(key string) {
	c.T.Helper()
	var want protocol.Buffer
	want.PutText(protocol.Text{Color: protocol.ColorRed, Extra: []protocol.Text{
		{Translate: key},
	}})
	want.PutBool(false)
	var skipped []PushedPacket
	defer func() { c.Unread(skipped...) }()
	for packetID, data := range c.Packets(10 * time.Second) {
		if packetID == protocol.IDPlaySystemChat && slices.Equal(data, want.Bytes()) {
			return
		}
		skipped = append(skipped, PushedPacket{Id: packetID, Data: data})
	}
	c.T.Errorf("no %s refusal arrived", key)
}

func ExperienceSetup(t *testing.T, ops ...string) (*config.Config, func(*server.Server)) {
	t.Helper()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "survival"
	if len(ops) == 0 {
		return cfg, nil
	}
	records := make([]OpRecord, 0, len(ops))
	for _, name := range ops {
		records = append(records, OpRecord{
			UUID:  protocol.OfflineUUID(name).String(),
			Name:  name,
			Level: 2,
		})
	}
	return cfg, WriteOpsFile(t, records...)
}

type ExperienceReport struct {
	Progress float32
	Level    int32
	Total    int32
}

func ExpectCommandError(t *testing.T, c *Client, key string) {
	t.Helper()
	var want protocol.Buffer
	want.PutText(protocol.Text{
		Color: protocol.ColorRed,
		Extra: []protocol.Text{{Translate: key}},
	})
	want.PutBool(false) // in the chat window, not over the hotbar
	data := c.ExpectPlay(protocol.IDPlaySystemChat)
	if want := want.Bytes(); len(data) == 0 || string(data) != string(want) {
		t.Errorf("command error = % X, want % X", data, want)
	}
}

type OrbWatcher struct {
	t       *testing.T
	c       *Client
	OrbIDs  map[int32]int // Entity ID -> the value the orb is worth
	Slots   map[int]int32 // Window slot -> the damage the last slot packet carried
	Takes   []OrbTakeRecord
	Exps    []ExperienceReport
	Removed []int32
}

type OrbTakeRecord struct {
	Orb, Collector, Count int32
}

func NewOrbWatcher(t *testing.T, c *Client) *OrbWatcher {
	return &OrbWatcher{t: t, c: c, OrbIDs: map[int32]int{}, Slots: map[int]int32{}}
}

func (w *OrbWatcher) ReadUntilTicks(srv *server.Server, n uint64, stop func() bool) {
	w.t.Helper()
	if stop() {
		return
	}
	w.c.PumpTicks(srv, n, func(id int32, data []byte) bool {
		w.See(id, data)
		return stop()
	})
}

func (w *OrbWatcher) See(gotID int32, data []byte) {
	switch gotID {
	case protocol.IDPlaySpawnEntity:
		r := protocol.NewReader(data)
		id := r.ReadVarInt()
		r.ReadUUID()
		if kind := r.ReadVarInt(); kind == protocol.EntityTypeExperienceOrb {
			w.OrbIDs[id] = 0
		}
	case protocol.IDPlayEntityMetadata:
		w.ReadOrbMetadata(data)
	case protocol.IDPlayPickupItem:
		r := protocol.NewReader(data)
		orb := r.ReadVarInt()
		collector := r.ReadVarInt()
		count := r.ReadVarInt()
		if _, isOrb := w.OrbIDs[orb]; isOrb {
			w.Takes = append(w.Takes, OrbTakeRecord{Orb: orb, Collector: collector, Count: count})
		}
	case protocol.IDPlaySetExperience:
		r := protocol.NewReader(data)
		w.Exps = append(w.Exps, ExperienceReport{
			Progress: r.ReadF32(),
			Level:    r.ReadVarInt(),
			Total:    r.ReadVarInt(),
		})
		if err := r.Err(); err != nil {
			w.t.Fatalf("set experience: %v", err)
		}
		if r.Remaining() != 0 {
			w.t.Errorf("set experience has %d bytes left over", r.Remaining())
		}
	case protocol.IDPlayContainerSlot:
		r := protocol.NewReader(data)
		r.ReadVarInt() // Window ID
		r.ReadVarInt() // State ID
		slot := int(r.ReadI16())
		if stack, ok := r.ReadSlot(); ok {
			w.Slots[slot] = stack.Damage
		}
	case protocol.IDPlayRemoveEntities:
		r := protocol.NewReader(data)
		for range r.ReadVarInt() {
			w.Removed = append(w.Removed, r.ReadVarInt())
		}
	}
}

func (w *OrbWatcher) LastExperience() ExperienceReport {
	w.t.Helper()
	if len(w.Exps) == 0 {
		w.t.Fatal("no Set Experience packet arrived")
	}
	return w.Exps[len(w.Exps)-1]
}

func (w *OrbWatcher) ReadOrbMetadata(data []byte) {
	w.t.Helper()
	id := protocol.NewReader(data).ReadVarInt()
	if _, orb := w.OrbIDs[id]; !orb {
		return // someone else's state
	}
	m, _ := MetadataFor(w.t, data, id)
	for _, e := range m {
		if e.Index != protocol.MetadataIndexOrbValue || e.Typ != protocol.MetadataVarInt {
			w.t.Fatalf("orb metadata field %d of type %d, want the orb's integer value", e.Index, e.Typ)
		}
		w.OrbIDs[id] = int(e.VarintVal)
	}
}

func (w *OrbWatcher) OrbValues() []int {
	w.t.Helper()
	values := make([]int, 0, len(w.OrbIDs))
	for _, v := range w.OrbIDs {
		values = append(values, v)
	}
	return values
}

type FallingSpawn struct {
	EntityID int32
	Uuid     uuid.UUID
	X, Y, Z  float64
	Data     int32
}

func (c *Client) AwaitFallingSpawn() FallingSpawn {
	c.T.Helper()
	return c.AwaitFallingSpawnSeeing(nil)
}

func (c *Client) AwaitFallingSpawnSeeing(seen func(entityType int32)) FallingSpawn {
	c.T.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if packetID != protocol.IDPlaySpawnEntity {
			continue
		}
		r := protocol.NewReader(data)
		spawn := FallingSpawn{EntityID: r.ReadVarInt(), Uuid: r.ReadUUID()}
		if got := r.ReadVarInt(); got != protocol.EntityTypeFallingBlock {
			if seen != nil {
				seen(got)
			}
			continue // another body's arrival
		}
		spawn.X, spawn.Y, spawn.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
		r.ReadLpVec3() // velocity
		r.ReadAngle()  // Pitch
		r.ReadAngle()  // Yaw
		r.ReadAngle()  // head yaw
		spawn.Data = r.ReadVarInt()
		if err := r.Err(); err != nil {
			c.T.Fatalf("falling block spawn: %v", err)
		}
		if r.Remaining() != 0 {
			c.T.Errorf("falling block spawn has %d bytes left over", r.Remaining())
		}
		return spawn
	}
	c.T.Fatalf("no falling block spawn arrived within %s", ExpectTimeout)
	return FallingSpawn{}
}

func (c *Client) AwaitBlockState(x, y, z int32, want uint16) {
	c.T.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		switch packetID {
		case protocol.IDPlayBlockUpdate, protocol.IDPlaySectionBlocks:
			if _, ok := c.takeCell(packetID, data, func(ch BlockChange) bool {
				return ch.X == x && ch.Y == y && ch.Z == z && ch.State == want
			}); ok {
				return
			}
		}
	}
	c.T.Fatalf("no block update for (%d, %d, %d) = %d within %s", x, y, z, want, ExpectTimeout)
}

func (c *Client) AwaitFallingRemoval(entityID int32) {
	c.T.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		switch packetID {
		case protocol.IDPlayRemoveEntities:
			r := protocol.NewReader(data)
			count := r.ReadVarInt()
			found := false
			for range count {
				if r.ReadVarInt() == entityID {
					found = true
				}
			}
			if err := r.Err(); err != nil {
				c.T.Fatalf("remove entities: %v", err)
			}
			if found {
				return
			}
		}
	}
	c.T.Fatalf("no removal of entity %d within %s", entityID, ExpectTimeout)
}

func (c *Client) JoinCaptureFalling(name string) FallingSpawn {
	c.T.Helper()
	var spawn FallingSpawn
	found := false
	for packetID, data := range c.Packets(JoinTimeout) {
		c.T.Helper()
		switch packetID {
		case protocol.IDPlaySpawnEntity:
			r := protocol.NewReader(data)
			e := FallingSpawn{EntityID: r.ReadVarInt(), Uuid: r.ReadUUID()}
			if got := r.ReadVarInt(); got == protocol.EntityTypeFallingBlock {
				e.X, e.Y, e.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
				r.ReadLpVec3() // velocity
				r.ReadAngle()  // Pitch
				r.ReadAngle()  // Yaw
				r.ReadAngle()  // head yaw
				e.Data = r.ReadVarInt()
				if err := r.Err(); err != nil {
					c.T.Fatalf("falling block spawn: %v", err)
				}
				if !found {
					spawn, found = e, true
				}
			}
		case protocol.IDPlayChunkBatchFinished:
			c.MarkLoaded()
			return spawn
		}
	}
	c.T.Fatalf("the join did not finish within %s", JoinTimeout)
	return FallingSpawn{}
}

func FrameItemID(t *testing.T, kind string) int32 {
	t.Helper()
	id, ok := registry.ItemID(kind)
	if !ok {
		t.Fatalf("the item registry carries no %s", kind)
	}
	return id
}

const (
	WallFrameX = 4.5
	WallFrameY = 64.5
	WallFrameZ = 4.96875
)

type FrameArrival struct {
	EntityID int32
	Identity uuid.UUID
	pitch    float32
	yaw      float32
	data     int32
	Item     protocol.ItemStack
	rotation int32
}

var frameNoise = Background.Or(EntityMoves).Or(BlockChanges).With(
	protocol.IDPlayAckBlockChange, protocol.IDPlayContainerContent, protocol.IDPlayContainerSlot,
	protocol.IDPlayEntityEquipment, protocol.IDPlayEntityMetadata,
	protocol.IDPlayPlayerInfoUpdate, protocol.IDPlaySetEntityMotion, protocol.IDPlaySetHealth,
	protocol.IDPlaySoundEffect, protocol.IDPlaySwingAnimation, protocol.IDPlaySystemChat,
	protocol.IDPlayUpdateAttributes, protocol.IDPlayWorldEvent)

func (c *Client) ExpectFrameSpawn(t *testing.T, wantType int32, x, y, z, wantYaw, wantPitch float64, wantDir int32) FrameArrival {
	t.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if frameNoise.Has(packetID) {
			continue
		}
		switch packetID {
		case protocol.IDPlaySpawnEntity:
			r := protocol.NewReader(data)
			got := FrameArrival{EntityID: r.ReadVarInt()}
			got.Identity = r.ReadUUID()
			if typ := r.ReadVarInt(); typ != wantType {
				continue // another body's arrival
			}
			px, py, pz := r.ReadF64(), r.ReadF64(), r.ReadF64()
			r.ReadLpVec3()
			got.pitch = r.ReadAngle()
			got.yaw = r.ReadAngle()
			r.ReadAngle() // head yaw, which a frame does not turn
			got.data = r.ReadVarInt()
			if err := r.Err(); err != nil {
				t.Fatalf("frame spawn: %v", err)
			}
			if r.Remaining() != 0 {
				t.Errorf("frame spawn has %d bytes left over", r.Remaining())
			}
			if px != x || py != y || pz != z {
				t.Errorf("frame spawn at (%v, %v, %v), want the box centre (%v, %v, %v)",
					px, py, pz, x, y, z)
			}
			if got.data != wantDir {
				t.Errorf("frame spawn data = %d, want the direction %d", got.data, wantDir)
			}
			if yaw := got.yaw; float64(yaw) != wantYaw {
				t.Errorf("frame yaw = %v degrees, want %v", yaw, wantYaw)
			}
			if pitch := got.pitch; float64(pitch) != wantPitch {
				t.Errorf("frame pitch = %v degrees, want %v", pitch, wantPitch)
			}
			got.Item, got.rotation = ExpectFrameMetadata(t, c, got.EntityID, wantDir)
			return got
		default:
			c.T.Fatalf("unexpected packet 0x%02X while waiting for a frame", packetID)
		}
	}
	t.Fatalf("no frame arrived within %s", ExpectTimeout)
	return FrameArrival{}
}

var frameMetaNoise = Background.Or(BlockChanges).With(
	protocol.IDPlayAckBlockChange, protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment,
	protocol.IDPlayEntityPosition, protocol.IDPlayEntityPositionRot,
	protocol.IDPlayEntityRotation, protocol.IDPlayHeadRotation, protocol.IDPlayPlayerInfoUpdate,
	protocol.IDPlaySoundEffect, protocol.IDPlaySpawnEntity, protocol.IDPlaySwingAnimation,
	protocol.IDPlaySystemChat)

func ExpectFrameMetadata(t *testing.T, c *Client, entityID, wantDir int32) (item protocol.ItemStack, rotation int32) {
	t.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if frameMetaNoise.Has(packetID) {
			continue
		}
		switch packetID {
		case protocol.IDPlayEntityMetadata:
			r := protocol.NewReader(data)
			if got := r.ReadVarInt(); got != entityID {
				continue // another body's state
			}
			fields, ok := ReadMetadata(r)
			if !ok {
				t.Fatalf("the frame's metadata carries a field this reader does not know")
			}
			if len(fields) != 3 {
				t.Fatalf("a plain frame's metadata carries %d fields, want the direction, item and rotation", len(fields))
			}
			if d := fields[0]; d.Index != protocol.MetadataIndexHangingDirection ||
				d.Typ != protocol.MetadataDirection || d.VarintVal != wantDir {
				t.Fatalf("the direction = field %d of type %d value %d, want field %d of type %d, the direction %d",
					d.Index, d.Typ, d.VarintVal, protocol.MetadataIndexHangingDirection, protocol.MetadataDirection, wantDir)
			}
			if itemField := fields[1]; itemField.Index != protocol.MetadataIndexFrameItem ||
				itemField.Typ != protocol.MetadataSlot {
				t.Fatalf("the item = field %d of type %d, want field %d of type %d",
					itemField.Index, itemField.Typ, protocol.MetadataIndexFrameItem, protocol.MetadataSlot)
			}
			if rotationField := fields[2]; rotationField.Index != protocol.MetadataIndexFrameRotation ||
				rotationField.Typ != protocol.MetadataVarInt || rotationField.VarintVal < 0 || rotationField.VarintVal > 7 {
				t.Fatalf("the rotation = field %d of type %d value %d, want field %d of type %d in 0..7",
					rotationField.Index, rotationField.Typ, rotationField.VarintVal,
					protocol.MetadataIndexFrameRotation, protocol.MetadataVarInt)
			}
			return fields[1].SlotVal, fields[2].VarintVal
		default:
			c.T.Fatalf("unexpected packet 0x%02X while waiting for the frame's metadata", packetID)
		}
	}
	t.Fatalf("no metadata for the frame arrived within %s", ExpectTimeout)
	return protocol.ItemStack{}, 0
}

var frameFieldNoise = Background.Or(EntityMoves).Or(BlockChanges).With(
	protocol.IDPlayAckBlockChange, protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment,
	protocol.IDPlayPlayerInfoUpdate, protocol.IDPlayRemoveEntities,
	protocol.IDPlaySetEntityMotion, protocol.IDPlaySoundEffect, protocol.IDPlaySpawnEntity,
	protocol.IDPlaySwingAnimation, protocol.IDPlaySystemChat, protocol.IDPlayWorldEvent)

func FrameMetadataField(t *testing.T, c *Client, entityID, index int32) *MetaEntry {
	t.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if frameFieldNoise.Has(packetID) {
			continue
		}
		switch packetID {
		case protocol.IDPlayEntityMetadata:
			r := protocol.NewReader(data)
			if got := r.ReadVarInt(); got != entityID {
				continue
			}
			fields, ok := ReadMetadata(r)
			if !ok {
				t.Fatalf("the frame's metadata carries a field this reader does not know")
			}
			if f := MetaOf(fields, uint8(index)); f != nil {
				return f
			}
		default:
			c.T.Fatalf("unexpected packet 0x%02X while waiting for the frame's metadata", packetID)
		}
	}
	t.Fatalf("no metadata for the frame %d arrived within %s", entityID, ExpectTimeout)
	return nil
}

func FrameItemSlot(t *testing.T, c *Client, entityID int32) protocol.ItemStack {
	t.Helper()
	return FrameMetadataField(t, c, entityID, protocol.MetadataIndexFrameItem).SlotVal
}

func ExpectDroppedStack(t *testing.T, c *Client) protocol.ItemStack {
	t.Helper()
	dropped := c.AwaitSpawn(protocol.EntityTypeItem)
	meta := c.AwaitMetadataFor(dropped.EntityID)
	if item := MetaOf(meta, protocol.MetadataIndexItemSlot); item != nil {
		return item.SlotVal
	}
	t.Fatal("the drop's metadata carries no item slot")
	return protocol.ItemStack{}
}

func SurvivalConfig() *config.Config {
	cfg := config.Default()
	cfg.OnlineMode = false
	return cfg
}

type DroppedItem struct {
	EntityID   int32
	X, Y, Z    float64
	Vx, Vy, Vz float64
	Stack      protocol.ItemStack
}

func (c *Client) EnterWorldAndReportEntity(name string) int32 {
	c.T.Helper()
	var entityID int32
	var arrived bool
	for packetID, data := range c.Packets(JoinTimeout) {
		c.T.Helper()
		switch {
		case packetID == protocol.IDPlayLogin && !arrived:
			entityID = protocol.NewReader(data).ReadI32()
			arrived = true
		case packetID == protocol.IDPlayChunkBatchFinished:
			if !arrived {
				c.T.Fatal("the join sequence ended before the login arrived")
			}
			c.MarkLoaded()
			return entityID
		}
	}
	c.T.Fatalf("the join did not finish within %s", JoinTimeout)
	return 0
}

var itemBackground = Background.Or(BlockChanges).Or(ChunkLoad).Or(EntityMoves).With(
	protocol.IDPlayAckBlockChange, protocol.IDPlayWorldEvent, protocol.IDPlaySoundEffect,
	protocol.IDPlaySetEntityMotion, protocol.IDPlaySetHealth, protocol.IDPlayDamageEvent,
	protocol.IDPlayHurtAnimation, protocol.IDPlayCombatDeath, protocol.IDPlayLevelParticles,
	protocol.IDPlaySystemChat)

func (c *Client) ExpectItemPacket(packetID int32) []byte {
	c.T.Helper()
	return c.ExpectSkipping(packetID, itemBackground, func(id int32, data []byte) bool {
		if id != protocol.IDPlayEntityMetadata || packetID != protocol.IDPlaySpawnEntity {
			return false
		}
		body := protocol.NewReader(data).ReadVarInt()
		return body == c.PlayerEntityID || c.players[body]
	})
}

func (c *Client) ExpectDroppedItem() DroppedItem {
	c.T.Helper()
	r := protocol.NewReader(c.ExpectItemPacket(protocol.IDPlaySpawnEntity))
	item := DroppedItem{EntityID: r.ReadVarInt()}
	r.ReadUUID() // the item's own UUID, which nothing below needs
	if got := r.ReadVarInt(); got != protocol.EntityTypeItem {
		c.T.Fatalf("spawned entity type = %d, want %d (minecraft:item)", got, protocol.EntityTypeItem)
	}
	item.X, item.Y, item.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
	item.Vx, item.Vy, item.Vz = r.ReadLpVec3()
	r.ReadAngle() // Pitch, which an item does not turn
	r.ReadAngle() // Yaw
	r.ReadAngle() // head yaw
	if got := r.ReadVarInt(); got != 0 {
		c.T.Fatalf("item spawn carries type data %d, want none", got)
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("spawn entity (item): %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("spawn entity (item) has %d bytes left over", r.Remaining())
	}

	m := protocol.NewReader(c.ExpectItemPacket(protocol.IDPlayEntityMetadata))
	if got := m.ReadVarInt(); got != item.EntityID {
		c.T.Errorf("item metadata for entity %d, want %d", got, item.EntityID)
	}
	if index := m.ReadU8(); index != protocol.MetadataIndexItemSlot {
		c.T.Fatalf("item metadata index %d, want %d (the Item slot)", index, protocol.MetadataIndexItemSlot)
	}
	if fieldType := m.ReadVarInt(); fieldType != protocol.MetadataSlot {
		c.T.Fatalf("item metadata field type %d, want %d (a slot)", fieldType, protocol.MetadataSlot)
	}
	stack, ok := m.ReadSlot()
	if !ok {
		c.T.Fatal("the item's stack did not read back")
	}
	item.Stack = stack
	if end := m.ReadU8(); end != protocol.MetadataEnd {
		c.T.Errorf("item metadata ended with %#02x, want the 0xFF terminator", end)
	}
	if err := m.Err(); err != nil {
		c.T.Fatalf("item metadata: %v", err)
	}
	if m.Remaining() != 0 {
		c.T.Errorf("item metadata has %d bytes left over", m.Remaining())
	}
	return item
}

func (c *Client) ExpectNothingItemish() {
	c.T.Helper()
	c.Send(protocol.IDPlayPingRequest, func(b *protocol.Buffer) { b.PutI64(1) })
	for gotID := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if itemBackground.Has(gotID) {
			continue
		}
		if gotID == protocol.IDPlayPingResponse {
			return
		}
		c.T.Fatalf("got packet 0x%02X while expecting silence, want only the ping's answer", gotID)
	}
	c.T.Fatalf("no ping response within %s", ExpectTimeout)
}

var breakNoise = Background.Or(EntityMoves).With(
	protocol.IDPlayBlockEntityData, protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment,
	protocol.IDPlayPlayerInfoUpdate, protocol.IDPlaySetEntityMotion, protocol.IDPlaySoundEffect,
	protocol.IDPlayWorldEvent)

func (c *Client) WaitBreakSettled() (BlockChange, DroppedItem) {
	c.T.Helper()
	var change BlockChange
	var drop DroppedItem
	gotUpdate, gotAck, gotDrop, gotStack := false, false, false, false
	for packetID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if breakNoise.Has(packetID) {
			continue
		}
		switch packetID {
		case protocol.IDPlayBlockUpdate:
			r := protocol.NewReader(data)
			change.X, change.Y, change.Z = r.ReadPosition()
			change.State = uint16(r.ReadVarInt())
			gotUpdate = true
		case protocol.IDPlaySectionBlocks:
			if cells := BlockChangesIn(c.T, packetID, data); len(cells) > 0 {
				change = cells[0]
				gotUpdate = true
			}
		case protocol.IDPlayAckBlockChange:
			gotAck = true
		case protocol.IDPlaySpawnEntity:
			r := protocol.NewReader(data)
			drop.EntityID = r.ReadVarInt()
			r.ReadUUID()
			if got := r.ReadVarInt(); got != protocol.EntityTypeItem {
				c.T.Fatalf("spawned entity type = %d, want %d (minecraft:item)", got, protocol.EntityTypeItem)
			}
			drop.X, drop.Y, drop.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
			drop.Vx, drop.Vy, drop.Vz = r.ReadLpVec3()
			r.ReadAngle()
			r.ReadAngle()
			r.ReadAngle()
			r.ReadVarInt()
			if err := r.Err(); err != nil {
				c.T.Fatalf("spawn entity (item): %v", err)
			}
			gotDrop = true
		case protocol.IDPlayEntityMetadata:
			m := protocol.NewReader(data)
			if got := m.ReadVarInt(); got != drop.EntityID {
				c.T.Fatalf("metadata for entity %d, want the drop's %d", got, drop.EntityID)
			}
			if index := m.ReadU8(); index != protocol.MetadataIndexItemSlot {
				c.T.Fatalf("item metadata index %d, want %d", index, protocol.MetadataIndexItemSlot)
			}
			if fieldType := m.ReadVarInt(); fieldType != protocol.MetadataSlot {
				c.T.Fatalf("item metadata field type %d, want %d", fieldType, protocol.MetadataSlot)
			}
			stack, ok := m.ReadSlot()
			if !ok {
				c.T.Fatal("the drop's stack did not read back")
			}
			drop.Stack = stack
			gotStack = true
		default:
			c.T.Fatalf("unexpected packet 0x%02X while reading a break's settlement", packetID)
		}
		if gotUpdate && gotAck && gotDrop && gotStack {
			break
		}
	}
	if !gotUpdate || !gotAck || !gotDrop || !gotStack {
		c.T.Fatalf("read break packets: nothing came within %s", ExpectTimeout)
	}
	return change, drop
}

func (c *Client) ExpectContainerSlot() (slot int16, stack protocol.ItemStack) {
	c.T.Helper()
	r := protocol.NewReader(c.ExpectItemPacket(protocol.IDPlayContainerSlot))
	if got := r.ReadVarInt(); got != 0 {
		c.T.Errorf("window ID = %d, want 0 (the player's own window)", got)
	}
	r.ReadVarInt() // State ID, which only open windows are about
	slot = r.ReadI16()
	stack, ok := r.ReadSlot()
	if !ok {
		c.T.Fatal("the corrected slot did not read back")
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("set container slot: %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("set container slot has %d bytes left over", r.Remaining())
	}
	return slot, stack
}

var blockChangeNoise = Background.Or(ChunkStream).Or(EntityMoves).With(
	protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment, protocol.IDPlayEntityEvent,
	protocol.IDPlayEntityMetadata, protocol.IDPlayPickupItem, protocol.IDPlayPlayerInfoUpdate,
	protocol.IDPlayRemoveEntities, protocol.IDPlaySetEntityMotion, protocol.IDPlaySoundEffect,
	protocol.IDPlaySpawnEntity, protocol.IDPlayWorldEvent)

func (c *Client) WaitBlockChanged() BlockChange {
	c.T.Helper()
	var update BlockChange
	gotUpdate, gotAck := false, false
	for packetID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if blockChangeNoise.Has(packetID) {
			continue
		}
		switch packetID {
		case protocol.IDPlayBlockUpdate:
			r := protocol.NewReader(data)
			update.X, update.Y, update.Z = r.ReadPosition()
			update.State = uint16(r.ReadVarInt())
			gotUpdate = true
		case protocol.IDPlaySectionBlocks:
			if cells := BlockChangesIn(c.T, packetID, data); len(cells) > 0 {
				update = cells[0]
				gotUpdate = true
			}
		case protocol.IDPlayAckBlockChange:
			gotAck = true
		default:
			c.T.Fatalf("unexpected packet 0x%02X while reading a block change", packetID)
		}
		if gotUpdate && gotAck {
			break
		}
	}
	if !gotUpdate || !gotAck {
		c.T.Fatalf("read block change: nothing came within %s", ExpectTimeout)
	}
	return update
}

func (c *Client) ExpectPickup(itemEntityID, collectorID int32) {
	c.T.Helper()
	r := protocol.NewReader(c.ExpectItemPacket(protocol.IDPlayPickupItem))
	if got := r.ReadVarInt(); got != itemEntityID {
		c.T.Errorf("collected entity = %d, want %d", got, itemEntityID)
	}
	if got := r.ReadVarInt(); got != collectorID {
		c.T.Errorf("collector entity = %d, want %d", got, collectorID)
	}
	if got := r.ReadVarInt(); got != 1 {
		c.T.Errorf("pickup count = %d, want 1 (the whole stack)", got)
	}
	if err := r.Err(); err != nil {
		c.T.Fatalf("pickup item: %v", err)
	}
	if r.Remaining() != 0 {
		c.T.Errorf("pickup item has %d bytes left over", r.Remaining())
	}

	remove := protocol.NewReader(c.ExpectItemPacket(protocol.IDPlayRemoveEntities))
	if got := remove.ReadVarInt(); got != 1 {
		c.T.Fatalf("removed entities = %d, want the one that was picked up", got)
	}
	if got := remove.ReadVarInt(); got != itemEntityID {
		c.T.Errorf("removed entity = %d, want %d", got, itemEntityID)
	}
	if err := remove.Err(); err != nil {
		c.T.Fatalf("remove entities: %v", err)
	}
	if remove.Remaining() != 0 {
		c.T.Errorf("remove entities has %d bytes left over", remove.Remaining())
	}
}

func (c *Client) MoveStep(x, y, z float64, onGround bool) {
	c.T.Helper()
	flags := uint8(0)
	if onGround {
		flags = 0x01
	}
	c.Send(protocol.IDPlayPositionAndRotation, func(b *protocol.Buffer) {
		b.PutF64(x)
		b.PutF64(y)
		b.PutF64(z)
		b.PutF32(0) // Yaw: facing south, the +Z a throw is measured against
		b.PutF32(0) // Pitch
		b.PutU8(flags)
	})
}

func (c *Client) StartDiggingHere(x, y, z int32) {
	c.T.Helper()
	c.Send(protocol.IDPlayPlayerAction, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.PlayerActionStartedDigging)
		b.PutPosition(x, y, z)
		b.PutI8(0)     // face, which the server does not read here
		b.PutVarInt(1) // sequence
	})
}

func (c *Client) DropKey(wholeStack bool) {
	c.T.Helper()
	c.Send(protocol.IDPlayPlayerAction, func(b *protocol.Buffer) {
		status := int32(protocol.PlayerActionDropItem)
		if wholeStack {
			status = protocol.PlayerActionDropItemStack
		}
		b.PutVarInt(status)
		b.PutPosition(0, 0, 0) // which the drop actions carry no position for
		b.PutI8(0)             // face
		b.PutVarInt(0)         // sequence
	})
}

var PaintingWallState = registry.MustState("minecraft:stone", nil)

func BuildPaintingWall(srv *server.Server, x, y0, y1, z0, z1 int32) {
	for z := z0; z <= z1; z++ {
		for y := y0; y <= y1; y++ {
			srv.SetBlock(x, y, z, PaintingWallState)
		}
	}
}

type PaintingSpawn struct {
	EntityID int32
	Identity uuid.UUID
	x, y, z  float64
	Pitch    float32
	Yaw      float32
	data     int32
	dir      int32
	Variant  int32
}

func (c *Client) ExpectPaintingSpawn(t *testing.T, wantDir, x, y, z int32) PaintingSpawn {
	t.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		if got, ok := c.readPaintingSpawn(t, packetID, data, wantDir, x, y, z); ok {
			got.dir, got.Variant = c.ExpectPaintingMetadata(t, got.EntityID, wantDir)
			return got
		}
	}
	t.Fatalf("no painting arrived within %s", ExpectTimeout)
	return PaintingSpawn{}
}

func (c *Client) ExpectPaintingSpawnWithinTicks(srv *server.Server, n int, wantDir, x, y, z int32) PaintingSpawn {
	c.T.Helper()
	var got PaintingSpawn
	spawned := false
	if !c.ReadTicks(srv, n, func(packetID int32, data []byte) bool {
		if !spawned {
			got, spawned = c.readPaintingSpawn(c.T, packetID, data, wantDir, x, y, z)
			return false
		}
		var ok bool
		got.dir, got.Variant, ok = c.readPaintingMetadata(c.T, packetID, data, got.EntityID, wantDir)
		return ok
	}) {
		c.T.Fatalf("painting spawn and metadata did not arrive within %d ticks", n)
	}
	return got
}

var paintingNoise = EntityMoves.Or(BlockChanges).With(
	protocol.IDPlayContainerContent, protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment,
	protocol.IDPlayEntityMetadata, protocol.IDPlayPlayerInfoUpdate,
	protocol.IDPlaySetEntityMotion, protocol.IDPlaySetHealth, protocol.IDPlaySoundEffect,
	protocol.IDPlaySystemChat, protocol.IDPlayUpdateAttributes, protocol.IDPlayUpdateTime,
	protocol.IDPlayWorldEvent)

func (c *Client) readPaintingSpawn(t *testing.T, packetID int32, data []byte, wantDir, x, y, z int32) (PaintingSpawn, bool) {
	t.Helper()
	switch packetID {
	case protocol.IDPlaySpawnEntity:
		r := protocol.NewReader(data)
		got := PaintingSpawn{EntityID: r.ReadVarInt()}
		got.Identity = r.ReadUUID()
		if typ := r.ReadVarInt(); typ != protocol.EntityTypePainting {
			return PaintingSpawn{}, false // another body's arrival
		}
		got.x, got.y, got.z = r.ReadF64(), r.ReadF64(), r.ReadF64()
		r.ReadLpVec3()
		got.Pitch = r.ReadAngle()
		got.Yaw = r.ReadAngle()
		r.ReadAngle() // head yaw, which a painting does not turn
		got.data = r.ReadVarInt()
		if err := r.Err(); err != nil {
			t.Fatalf("painting spawn: %v", err)
		}
		if r.Remaining() != 0 {
			t.Errorf("painting spawn has %d bytes left over", r.Remaining())
		}
		if got.x != float64(x) || got.y != float64(y) || got.z != float64(z) {
			t.Errorf("painting spawn at (%v, %v, %v), want the cell corner (%d, %d, %d)",
				got.x, got.y, got.z, x, y, z)
		}
		if got.data != wantDir {
			t.Errorf("painting spawn data = %d, want the direction %d", got.data, wantDir)
		}
		return got, true
	default:
		if !paintingNoise.Has(packetID) {
			c.T.Fatalf("unexpected packet 0x%02X while waiting for a painting", packetID)
		}
	}
	return PaintingSpawn{}, false
}

func (c *Client) ExpectPaintingMetadata(t *testing.T, entityID int32, wantDir int32) (dir, variant int32) {
	t.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		if dir, variant, ok := c.readPaintingMetadata(t, packetID, data, entityID, wantDir); ok {
			return dir, variant
		}
	}
	t.Fatalf("no metadata for the painting arrived within %s", ExpectTimeout)
	return 0, 0
}

var paintingMetaNoise = EntityMoves.With(
	protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment, protocol.IDPlaySetEntityMotion,
	protocol.IDPlaySystemChat, protocol.IDPlayUpdateTime)

func (c *Client) readPaintingMetadata(t *testing.T, packetID int32, data []byte, entityID, wantDir int32) (dir, variant int32, ok bool) {
	t.Helper()
	switch packetID {
	case protocol.IDPlayEntityMetadata:
		r := protocol.NewReader(data)
		if got := r.ReadVarInt(); got != entityID {
			return 0, 0, false // another body's state
		}
		var fields []MetaEntry
		for r.Err() == nil {
			index := r.ReadU8()
			if index == protocol.MetadataEnd {
				break
			}
			e := MetaEntry{Index: index, Typ: r.ReadVarInt()}
			switch e.Typ {
			case protocol.MetadataDirection, protocol.MetadataPaintingVariant:
				e.VarintVal = r.ReadVarInt()
			default:
				t.Fatalf("painting metadata carries field %d of type %d, want only the direction and the variant",
					index, e.Typ)
			}
			fields = append(fields, e)
		}
		if err := r.Err(); err != nil {
			t.Fatalf("painting metadata: %v", err)
		}
		if r.Remaining() != 0 {
			t.Errorf("painting metadata has %d bytes left over", r.Remaining())
		}
		if len(fields) != 2 {
			t.Fatalf("painting metadata carries %d fields, want the direction and the variant", len(fields))
		}
		if fields[0].Index != 8 || fields[0].Typ != protocol.MetadataDirection || fields[0].VarintVal != wantDir {
			t.Errorf("the hanging direction = field %d of type %d value %d, want field 8 of type %d, the direction %d",
				fields[0].Index, fields[0].Typ, fields[0].VarintVal, protocol.MetadataDirection, wantDir)
		}
		if fields[1].Index != 9 || fields[1].Typ != protocol.MetadataPaintingVariant {
			t.Fatalf("the variant = field %d of type %d, want field 9 of type %d",
				fields[1].Index, fields[1].Typ, protocol.MetadataPaintingVariant)
		}
		if fields[1].VarintVal <= 0 {
			t.Fatalf("the variant travelled as %d, want a registry ID plus one", fields[1].VarintVal)
		}
		return fields[0].VarintVal, fields[1].VarintVal - 1, true
	default:
		if !paintingMetaNoise.Has(packetID) {
			c.T.Fatalf("unexpected packet 0x%02X while waiting for painting metadata", packetID)
		}
	}
	return 0, 0, false
}

func (c *Client) ExpectPaintingSound(t *testing.T, sound string, x, y, z float64) {
	t.Helper()
	r := protocol.NewReader(c.ExpectPlay(protocol.IDPlaySoundEffect))
	if id, ok := registry.SoundEventID(sound); !ok || r.ReadVarInt() != id+1 {
		t.Errorf("the sound was not %s", sound)
		return
	}
	if got := r.ReadVarInt(); got != protocol.SoundCategoryNeutral {
		t.Errorf("painting sound category = %d, want %d (neutral)", got, protocol.SoundCategoryNeutral)
	}
	if sx, sy, sz := r.ReadI32(), r.ReadI32(), r.ReadI32(); sx != int32(x*8) || sy != int32(y*8) || sz != int32(z*8) {
		t.Errorf("painting sound at (%d, %d, %d) eighths, want the centre (%v, %v, %v) of the box",
			sx, sy, sz, x, y, z)
	}
	if volume, pitch := r.ReadF32(), r.ReadF32(); volume != 1 || pitch != 1 {
		t.Errorf("painting sound volume %v pitch %v, want 1 and 1", volume, pitch)
	}
	if err := r.Err(); err != nil {
		t.Fatalf("sound effect: %v", err)
	}
	if r.Remaining() != 8 {
		t.Errorf("sound effect has %d bytes left over, want the 8 of the seed", r.Remaining())
	}
}

func (c *Client) ExpectPaintingRemoval(t *testing.T, entityID int32) {
	t.Helper()
	r := protocol.NewReader(c.ExpectPlay(protocol.IDPlayRemoveEntities))
	if got := r.ReadVarInt(); got != 1 {
		t.Fatalf("removed entities = %d, want 1", got)
	}
	if got := r.ReadVarInt(); got != entityID {
		t.Errorf("removed entity = %d, want the painting's %d", got, entityID)
	}
	if err := r.Err(); err != nil {
		t.Fatalf("remove entities: %v", err)
	}
	if r.Remaining() != 0 {
		t.Errorf("remove entities has %d bytes left over", r.Remaining())
	}
}

func ASpawnOfWithinTicks(c *Client, srv *server.Server, n int, spawnType int32) bool {
	c.T.Helper()
	return c.ReadTicks(srv, n, func(packetID int32, data []byte) bool {
		if packetID != protocol.IDPlaySpawnEntity {
			return false
		}
		r := protocol.NewReader(data)
		r.ReadVarInt()
		r.ReadUUID()
		return r.ReadVarInt() == spawnType
	})
}

func PaintingWatchers(t *testing.T, connect func() *Client) (actor, watcher *Client, actorEntityID int32) {
	t.Helper()
	watcher = connect()
	watcher.Join("Watcher")

	actor = connect()
	actor.Join("Actor")

	actorEntityID = watcher.ExpectPlayerAdded("Actor")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")
	return actor, watcher, actorEntityID
}

func PaintingItem(t *testing.T) int32 {
	t.Helper()
	painting, ok := registry.ItemID("minecraft:painting")
	if !ok {
		t.Fatal("the item registry carries no painting")
	}
	return painting
}

func PaintingVariantID(t *testing.T, name string) int32 {
	t.Helper()
	variants, ok := registry.Get("minecraft:painting_variant")
	if !ok {
		t.Fatal("the registry carries no painting variants")
	}
	id := variants.ID(name)
	if id < 0 {
		t.Fatalf("the painting registry has no %s", name)
	}
	return id
}

func PaintingStack(t *testing.T, variant int32) protocol.ItemStack {
	t.Helper()
	var value protocol.Buffer
	value.PutVarInt(variant + 1)
	return protocol.ItemStack{
		ItemID: PaintingItem(t),
		Count:  1,
		Raw: []protocol.RawComponent{{
			Type: protocol.DataComponentPaintingVariant,
			Data: value.Bytes(),
		}},
	}
}

func (c *Client) MetaEntryWithinTicks(srv *server.Server, n int, entityID int32, index uint8) (MetaEntry, bool) {
	c.T.Helper()
	var found MetaEntry
	ok := c.ReadTicks(srv, n, func(id int32, data []byte) bool {
		if id != protocol.IDPlayEntityMetadata {
			return false
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != entityID {
			return false
		}
		entries, good := ReadMetadata(r)
		if !good {
			c.T.Fatalf("metadata for entity %d carries a field this reader does not know", entityID)
		}
		for _, e := range entries {
			if e.Index == index {
				found = e
				return true
			}
		}
		return false
	})
	return found, ok
}

type EntityPositionSync struct {
	ID        int32
	X, Y, Z   float64
	Yaw       float32
	Pitch     float32
	OnGround  bool
	Stepped   bool
	StepTicks int32
}

func ParseEntityPositionSync(data []byte) EntityPositionSync {
	r := protocol.NewReader(data)
	p := EntityPositionSync{ID: r.ReadVarInt()}
	p.Stepped = r.ReadVarInt() == 1
	steps := int32(1)
	if p.Stepped {
		steps = r.ReadVarInt()
	}
	for range steps {
		p.X, p.Y, p.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
		if p.Stepped {
			p.StepTicks = r.ReadVarInt()
		}
	}
	p.Yaw, p.Pitch, p.OnGround = r.ReadF32(), r.ReadF32(), r.ReadBool()
	return p
}

func ZlibChunkRecord(t *testing.T, root nbt.Compound) []byte {
	t.Helper()
	encoded, err := nbt.Encode("", root)
	if err != nil {
		t.Fatalf("encode the record: %v", err)
	}
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	if _, err := zw.Write(encoded); err != nil {
		t.Fatalf("compress the record: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("compress the record: %v", err)
	}
	out := append([]byte{0, 0, 0, 0, 2}, compressed.Bytes()...)
	binary.BigEndian.PutUint32(out[:4], uint32(len(out)-4))
	return out
}
