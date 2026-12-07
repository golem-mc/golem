package servertest

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const (
	AttrArmor                   = 1
	AttrArmorToughness          = 2
	AttrAttackDamage            = 3
	AttrAttackSpeed             = 5
	AttrBlockReach              = 8
	AttrEntityReach             = 13
	AttrKnockbackResistance     = 20
	AttrLuck                    = 21
	AttrMaxAbsorption           = 22
	AttrMiningEfficiency        = 24
	AttrMovementSpeed           = 26
	AttrSneakingSpeed           = 31
	AttrWaterMovementEfficiency = 37
)

type AttrModifier struct {
	Id        string
	Amount    float64
	Operation int32
}

type AttrEntry struct {
	Base      float64
	Modifiers []AttrModifier
}

func AttrMod(id string, amount float64, operation int32) AttrModifier {
	return AttrModifier{Id: id, Amount: amount, Operation: operation}
}

func Modifier(e AttrEntry, id string) (AttrModifier, bool) {
	for _, m := range e.Modifiers {
		if m.Id == id {
			return m, true
		}
	}
	return AttrModifier{}, false
}

func (e AttrEntry) Value() float64 {
	v := e.Base
	for _, m := range e.Modifiers {
		if m.Operation == 0 {
			v += m.Amount
		}
	}
	return v
}

func ReadAttributes(t *testing.T, data []byte) (int32, map[int32]AttrEntry) {
	t.Helper()
	r := protocol.NewReader(data)
	entityID := r.ReadVarInt()
	entries := map[int32]AttrEntry{}
	for range r.ReadVarInt() {
		id := r.ReadVarInt()
		e := AttrEntry{Base: r.ReadF64()}
		for range r.ReadVarInt() {
			e.Modifiers = append(e.Modifiers, AttrModifier{r.ReadString(32767), r.ReadF64(), r.ReadVarInt()})
		}
		entries[id] = e
	}
	if err := r.Err(); err != nil {
		t.Fatalf("update attributes: %v", err)
	}
	if r.Remaining() != 0 {
		t.Errorf("update attributes has %d bytes left over", r.Remaining())
	}
	return entityID, entries
}

func (c *Client) AwaitAttributes(entityID, attribute int32, done func(AttrEntry) bool) map[int32]AttrEntry {
	c.T.Helper()
	c.SeePlayerAttributes = true
	defer func() { c.SeePlayerAttributes = false }()
	for id, data := range c.Packets(ExpectTimeout) {
		if id != protocol.IDPlayUpdateAttributes {
			continue
		}
		got, entries := ReadAttributes(c.T, data)
		if e, ok := entries[attribute]; got == entityID && ok && done(e) {
			return entries
		}
	}
	c.T.Fatalf("no update attributes for entity %d with attribute %d within %s", entityID, attribute, ExpectTimeout)
	return nil
}

var windowOpenNoise = Background.Or(EntityMoves).Or(BlockChanges).With(
	protocol.IDPlayAckBlockChange, protocol.IDPlayEntityEquipment, protocol.IDPlayEntityMetadata,
	protocol.IDPlayPlayerInfoUpdate, protocol.IDPlaySoundEffect, protocol.IDPlaySpawnEntity,
	protocol.IDPlaySystemChat, protocol.IDPlayWorldEvent)

func (w *WindowedClient) ExpectOpenTitle(menu, beType int32, x, y, z int32) ([]protocol.ItemStack, protocol.Text) {
	w.T.Helper()
	w.WantBlockEntityType = beType
	defer func() { w.WantBlockEntityType = -1 }()
	for id, data := range w.Packets(ExpectTimeout) {
		w.T.Helper()
		if w.Record(id, data) {
			continue
		}
		if windowOpenNoise.Has(id) {
			continue
		}
		switch id {
		case protocol.IDPlayBlockEntityData:
			w.T.Fatal("block entity data arrived while the window was opening; vanilla sends none")
		case protocol.IDPlayContainerContent:
			if got := protocol.NewReader(data).ReadVarInt(); got != 0 {
				w.T.Fatalf("content for window %d arrived while the window was opening", got)
			}
		case protocol.IDPlayOpenScreen:
			r := protocol.NewReader(data)
			window := r.ReadVarInt()
			if got := r.ReadVarInt(); got != menu {
				w.T.Errorf("open screen menu = %d, want %d", got, menu)
			}
			tag, _, err := nbt.DecodeNetwork(r.Rest())
			if err != nil {
				w.T.Fatalf("open screen title: %v", err)
			}
			title, ok := protocol.TextOf(tag)
			if !ok {
				w.T.Fatalf("open screen title is not a text component: %v", tag)
			}
			w.Window = window
			return w.ExpectWindowContent(), title
		default:
			w.T.Fatalf("unexpected packet 0x%02X while the window was opening", id)
		}
	}
	w.T.Fatalf("read the open's packets: nothing came within %s", ExpectTimeout)
	return nil, protocol.Text{}
}

func BlockStateValue(t *testing.T, props ...[2]string) []byte {
	t.Helper()
	var value protocol.Buffer
	value.PutVarInt(int32(len(props)))
	for _, kv := range props {
		value.PutString(kv[0])
		value.PutString(kv[1])
	}
	return value.Bytes()
}

func ItemWithBlockState(t *testing.T, name string, props ...[2]string) protocol.ItemStack {
	t.Helper()
	id, ok := registry.ItemID(name)
	if !ok {
		t.Fatalf("the registry has no %s", name)
	}
	return protocol.ItemStack{ItemID: id, Count: 1,
		Raw: []protocol.RawComponent{
			{Type: protocol.DataComponentBlockState, Data: BlockStateValue(t, props...)},
		}}
}

func PickedEntityStack(t *testing.T, c *Client, entityID int32) protocol.ItemStack {
	t.Helper()
	c.PickEntity(entityID)
	return c.ExpectPickedSlot(t)
}

func (c *Client) PickEntity(entityID int32) { c.pickEntity(entityID, false) }

func (c *Client) PickEntityWithData(entityID int32) { c.pickEntity(entityID, true) }

func (c *Client) pickEntity(entityID int32, includeData bool) {
	c.Send(protocol.IDPlayPickItemFromEntity, func(b *protocol.Buffer) {
		b.PutVarInt(entityID)
		b.PutBool(includeData)
	})
}

func (c *Client) ExpectPickedSlot(t *testing.T) protocol.ItemStack {
	t.Helper()
	c.ExpectWithinTicks(nil, 0, protocol.IDPlayHeldItem)
	r := protocol.NewReader(c.ExpectWithinTicks(nil, 0, protocol.IDPlayContainerSlot))
	r.ReadVarInt() // Window ID
	r.ReadVarInt() // State ID
	r.ReadI16()    // Slot
	stack, ok := r.ReadSlot()
	if !ok || r.Err() != nil {
		t.Fatalf("set container slot did not carry a stack: %v", r.Err())
	}
	return stack
}

func PickedStack(t *testing.T, c *Client, x, y, z int32, includeData bool) protocol.ItemStack {
	t.Helper()
	c.Send(protocol.IDPlayPickItemFromBlock, func(b *protocol.Buffer) {
		b.PutPosition(x, y, z)
		b.PutBool(includeData)
	})
	return c.ExpectPickedSlot(t)
}

func SharpnessID(t *testing.T) int32 {
	t.Helper()
	id, ok := registry.EnchantmentID("minecraft:sharpness")
	if !ok {
		t.Fatal("the registry has no sharpness")
	}
	return id
}

func EnchantedStack(t *testing.T, item, enchantment string, level int32) protocol.ItemStack {
	t.Helper()
	id, ok := registry.ItemID(item)
	if !ok {
		t.Fatalf("the item registry has no %s", item)
	}
	enchantID, ok := registry.EnchantmentID(enchantment)
	if !ok {
		t.Fatalf("the enchantment registry has no %s", enchantment)
	}
	return protocol.ItemStack{
		ItemID:       id,
		Count:        1,
		Enchantments: map[int32]int32{enchantID: level},
	}
}

var hurtNoise = EntityMoves.With(
	protocol.IDPlayCombatEnd,
	protocol.IDPlayCombatEnter,
	protocol.IDPlayContainerSlot,
	protocol.IDPlayDamageEvent,
	protocol.IDPlayEntityEquipment,
	protocol.IDPlayEntityEvent,
	protocol.IDPlayHurtAnimation,
	protocol.IDPlaySetEntityMotion,
	protocol.IDPlaySoundEffect,
	protocol.IDPlayUpdateTime)

func (c *Client) ExpectHealthAfterWear() HealthReport {
	c.T.Helper()
	for packetID, data := range c.Packets(5 * time.Second) {
		c.T.Helper()
		if hurtNoise.Has(packetID) {
			continue
		}
		switch packetID {
		case protocol.IDPlaySetHealth:
			report := c.parseHealth(data)
			if report.Health >= 20 {
				continue
			}
			return report
		default:
			c.T.Fatalf("unexpected packet 0x%02X while waiting for the hurt's health", packetID)
		}
	}
	c.T.Fatal("the hurt's health never arrived")
	return HealthReport{}
}

func (c *Client) SwapHotbarSlot(slot int16) {
	c.T.Helper()
	c.Send(protocol.IDPlayHeldItemIn, func(b *protocol.Buffer) { b.PutI16(slot) })
}

func ItemIDOrDie(t *testing.T, name string) int32 {
	t.Helper()
	id, ok := registry.ItemID(name)
	if !ok {
		t.Fatalf("the item registry has no %s", name)
	}
	return id
}

const (
	FistDamageTestBase = 1.0
	MaxHealthTestBase  = 20.0
)

var healthNoise = Background.Or(EntityMoves).Or(BlockChanges).With(
	protocol.IDPlayAckBlockChange, protocol.IDPlayCombatEnd, protocol.IDPlayCombatEnter,
	protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment,
	protocol.IDPlayEntityEvent, protocol.IDPlayEntityMetadata, protocol.IDPlayRemoveEntities,
	protocol.IDPlaySetEntityMotion, protocol.IDPlaySoundEffect, protocol.IDPlayWorldEvent)

func (c *Client) ExpectHealthish() HealthReport {
	c.T.Helper()
	return c.parseHealth(c.ExpectSkipping(protocol.IDPlaySetHealth, healthNoise))
}

func (c *Client) parseHealth(data []byte) HealthReport {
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

func (c *Client) DrainSurvivalTraffic() {
	c.T.Helper()
	c.Send(protocol.IDPlayPingRequest, func(b *protocol.Buffer) { b.PutI64(1) })
	for packetID := range c.Packets(ExpectTimeout) {
		switch packetID {
		case protocol.IDPlayPingResponse:
			return
		default:
		}
	}
	c.T.Fatalf("read drain: nothing came within %s", ExpectTimeout)
}

func (c *Client) UseItemRightClicks(hand int32) {
	c.T.Helper()
	c.Send(protocol.IDPlayUseItem, func(b *protocol.Buffer) {
		b.PutVarInt(hand)
		b.PutVarInt(1) // sequence
		b.PutF32(0)    // Yaw
		b.PutF32(0)    // Pitch
	})
}

func (c *Client) ReleaseUseItem() {
	c.T.Helper()
	c.Send(protocol.IDPlayPlayerAction, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.PlayerActionReleaseUseItem)
		b.PutPosition(0, 0, 0)
		b.PutI8(0)
		b.PutVarInt(0)
	})
}

func (c *Client) ExpectNothingDroppedish() {
	c.T.Helper()
	c.Send(protocol.IDPlayPingRequest, func(b *protocol.Buffer) { b.PutI64(1) })
	for packetID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		var dropped bool
		switch packetID {
		case protocol.IDPlayPingResponse:
			return
		case protocol.IDPlaySpawnEntity:
			r := protocol.NewReader(data)
			r.ReadVarInt()
			r.ReadUUID()
			dropped = r.ReadVarInt() == protocol.EntityTypeItem
		case protocol.IDPlayEntityMetadata:
			dropped = ItemStackMetadata(data).Count > 0
		case protocol.IDPlayPickupItem:
			dropped = true
		}
		if dropped {
			c.T.Fatalf("got packet 0x%02X while expecting no drop, want only the ping's answer", packetID)
		}
	}
	c.T.Fatalf("read packet: nothing came within %s", ExpectTimeout)
}

func (c *Client) ExpectHandState(entityID int32, flags uint8) {
	c.T.Helper()
	for packetID, data := range c.Packets(10 * time.Second) {
		c.T.Helper()
		switch packetID {
		case protocol.IDPlayEntityMetadata:
			r := protocol.NewReader(data)
			if got := r.ReadVarInt(); got != entityID {
				continue
			}
			m, ok := ReadMetadata(r)
			if !ok {
				c.T.Fatal("entity metadata did not decode")
			}
			m.Only(c.T, protocol.MetadataIndexEntityFlags, protocol.MetadataIndexPose, protocol.MetadataIndexSkinParts,
				protocol.MetadataIndexMainHand, protocol.MetadataIndexHandState)
			e := MetaOf(m, protocol.MetadataIndexHandState)
			seen := e != nil
			if seen {
				if e.Typ != protocol.MetadataByte {
					c.T.Fatalf("hand state of type %d, want a byte", e.Typ)
				}
				if e.ByteVal != flags {
					c.T.Errorf("hand state = %#02x, want %#02x", e.ByteVal, flags)
				}
			}
			if seen {
				return
			}
		default:
		}
	}
	c.T.Fatalf("no hand state arrived for entity %d within the wait", entityID)
}

type HeardSound struct {
	Name          string
	Category      int32
	X, Y, Z       int32 // eighths of a block
	Volume, Pitch float32
}

func CollectSoundsSettled(c *Client) ([]HeardSound, map[int32]int, map[int32]uint8) {
	c.T.Helper()
	return collectSounds(c.T, func(see func(id int32, data []byte)) { c.SettleAndCollect(see) })
}

func CollectSoundsTicks(c *Client, srv *server.Server, n int) ([]HeardSound, map[int32]int, map[int32]uint8) {
	c.T.Helper()
	return collectSounds(c.T, func(see func(id int32, data []byte)) {
		c.ReadTicks(srv, n, func(id int32, data []byte) bool { see(id, data); return false })
	})
}

func collectSounds(t *testing.T, read func(see func(id int32, data []byte))) ([]HeardSound, map[int32]int, map[int32]uint8) {
	t.Helper()
	var heard []HeardSound
	counts := map[int32]int{}
	handStates := map[int32]uint8{}
	read(func(id int32, data []byte) {
		counts[id]++
		switch id {
		case protocol.IDPlaySoundEffect:
			name, category, x, y, z, volume, pitch := ReadAmbient(t, data)
			heard = append(heard, HeardSound{
				Name:     name,
				Category: category,
				X:        x,
				Y:        y,
				Z:        z,
				Volume:   volume,
				Pitch:    pitch,
			})
		case protocol.IDPlayEntityMetadata:
			r := protocol.NewReader(data)
			entityID := r.ReadVarInt()
			m, _ := ReadMetadata(r)
			if e := MetaOf(m, protocol.MetadataIndexHandState); e != nil && e.Typ == protocol.MetadataByte {
				handStates[entityID] = e.ByteVal
			}
		}
	})
	return heard, counts, handStates
}

func CountSounds(heard []HeardSound, name string, category int32) int {
	n := 0
	for _, s := range heard {
		if s.Name == name && s.Category == category {
			n++
		}
	}
	return n
}

type BucketResult struct {
	Update BlockChange
	Slot   protocol.ItemStack
	Slots  map[int16]protocol.ItemStack
}

func (c *Client) ExpectBucketUseResult() BucketResult {
	return c.CollectBucketResult(player.HotbarSlot)
}

var bucketNoise = Background.Or(EntityMoves).With(
	protocol.IDPlayAckBlockChange,
	protocol.IDPlayEntityEquipment,
	protocol.IDPlayEntityEvent,
	protocol.IDPlayEntityMetadata,
	protocol.IDPlaySoundEffect,
	protocol.IDPlaySpawnEntity,
	protocol.IDPlayWorldEvent)

func (c *Client) CollectBucketResult(wantSlots ...int) (got BucketResult) {
	c.T.Helper()
	got.Slots = map[int16]protocol.ItemStack{}
	waiting := map[int]bool{}
	for _, slot := range wantSlots {
		waiting[slot] = true
	}
	var haveUpdate bool
	for packetID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if bucketNoise.Has(packetID) {
			continue
		}
		switch packetID {
		case protocol.IDPlayBlockUpdate:
			r := protocol.NewReader(data)
			got.Update.X, got.Update.Y, got.Update.Z = r.ReadPosition()
			got.Update.State = uint16(r.ReadVarInt())
			haveUpdate = true
		case protocol.IDPlayContainerSlot:
			r := protocol.NewReader(data)
			if window := r.ReadVarInt(); window != 0 {
				c.T.Fatalf("slot correction for window %d, want the player's own", window)
			}
			r.ReadVarInt() // State ID
			slot := r.ReadI16()
			stack, _ := r.ReadSlot()
			got.Slots[slot] = stack
			if int(slot) == player.HotbarSlot {
				got.Slot = stack
			}
			delete(waiting, int(slot))
		default:
			c.T.Fatalf("unexpected packet 0x%02X while reading a bucket's result", packetID)
		}
		if haveUpdate && len(waiting) == 0 {
			return got
		}
	}
	c.T.Fatalf("bucket result incomplete within %s (update %v, waiting %v)", ExpectTimeout, haveUpdate, waiting)
	return got
}

func CarryIntoNether(t *testing.T, srv *server.Server, c *Client, name string, x, z float64) {
	t.Helper()
	srv.MovePlayerToDimension(name, world.NetherName, x, 40, z)
	if !c.Pump(JoinTimeout, nil, func(int32, []byte) bool {
		return srv.PlayerDimension(name) == world.NetherName &&
			srv.ChunkLoadedInDimension(world.NetherName, int32(x), int32(z))
	}) {
		t.Fatalf("%s never arrived in the nether", name)
	}
}

func CollectDropsTicks(c *Client, srv *server.Server, n int, visit func(protocol.ItemStack) bool) {
	c.T.Helper()
	c.ReadTicks(srv, n, dropReader(visit))
}

func dropReader(visit func(protocol.ItemStack) bool) func(id int32, data []byte) bool {
	pending := int32(0) // the item entity whose stack is still awaited
	return func(gotID int32, data []byte) bool {
		switch gotID {
		case protocol.IDPlaySpawnEntity:
			if drop := ParseItemSpawn(data); drop.EntityID != 0 {
				pending = drop.EntityID
			}
		case protocol.IDPlayEntityMetadata:
			r := protocol.NewReader(data)
			if r.ReadVarInt() != pending {
				return false // another body's metadata; the item's is still to come
			}
			if r.ReadU8() != protocol.MetadataIndexItemSlot || r.ReadVarInt() != protocol.MetadataSlot {
				return false
			}
			stack, ok := r.ReadSlot()
			if !ok {
				return false
			}
			pending = 0
			return visit(stack)
		}
		return false
	}
}

func WriteMapSavedData(t *testing.T, level string, id int32, scale byte, locked bool, colours []byte) {
	t.Helper()
	data := nbt.Compound{
		"dimension": nbt.String("minecraft:overworld"),
		"xCenter":   nbt.Int(64),
		"zCenter":   nbt.Int(64),
		"scale":     nbt.Byte(scale),
		"colors":    nbt.ByteArray(colours),
	}
	if locked {
		data["locked"] = nbt.Byte(1)
	}
	WriteMapFile(t, level, id, 4903, data)
}

func WriteMapFile(t *testing.T, level string, id, dataVersion int32, data nbt.Compound) {
	t.Helper()
	encoded, err := nbt.Encode("", nbt.Compound{"data": data, "DataVersion": nbt.Int(dataVersion)})
	if err != nil {
		t.Fatalf("encode the map's saved data: %v", err)
	}
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	if _, err := gz.Write(encoded); err != nil {
		t.Fatalf("compress the map's saved data: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("compress the map's saved data: %v", err)
	}
	name := filepath.Join(level, "data", "minecraft", "maps", strconv.Itoa(int(id))+".dat")
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatalf("create %s: %v", filepath.Dir(name), err)
	}
	if err := os.WriteFile(name, compressed.Bytes(), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

const MapSide = 128

type MapIcon struct {
	TypeID  int32
	X, Y    byte
	Rot     byte
	name    string
	hasName bool
}

func (i MapIcon) Name() (string, bool) { return i.name, i.hasName }

type MapDataUpdate struct {
	id       int32
	Scale    byte
	Locked   bool
	HasIcons bool
	Icons    []MapIcon
	Columns  byte
	Rows     byte
	X, Z     byte
	Colours  []byte
}

func (m MapDataUpdate) ID() int32 { return m.id }

func ParseMapData(t *testing.T, data []byte) MapDataUpdate {
	t.Helper()
	r := protocol.NewReader(data)
	update := MapDataUpdate{id: r.ReadVarInt()}
	update.Scale = r.ReadU8()
	update.Locked = r.ReadBool()
	if update.HasIcons = r.ReadBool(); update.HasIcons {
		count := r.ReadVarInt()
		update.Icons = make([]MapIcon, 0, count)
		for range count {
			icon := MapIcon{TypeID: r.ReadVarInt()}
			icon.X = r.ReadU8() // where on the map it sits, x and z
			icon.Y = r.ReadU8()
			icon.Rot = r.ReadU8() // the direction it points
			if icon.hasName = r.ReadBool(); icon.hasName {
				if text, ok := protocol.ReadText(r); ok {
					icon.name = text.Plain()
				} else {
					t.Fatal("a map's icon carries a display name this reader cannot read")
				}
			}
			update.Icons = append(update.Icons, icon)
		}
	}
	update.Columns = r.ReadU8()
	if update.Columns > 0 {
		update.Rows = r.ReadU8()
		update.X = r.ReadU8() // the patch's origin: x, then z
		update.Z = r.ReadU8()
		update.Colours = r.ReadBytes(int32(update.Columns) * int32(update.Rows))
	}
	if err := r.Err(); err != nil {
		t.Fatalf("map item data: %v", err)
	}
	if r.Remaining() != 0 {
		t.Errorf("map item data has %d bytes left over", r.Remaining())
	}
	return update
}

func (c *Client) ExpectMapData(t *testing.T, id int32) MapDataUpdate {
	t.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if packetID != protocol.IDPlayMapData {
			continue
		}
		update := ParseMapData(t, data)
		if update.id != id {
			continue
		}
		return update
	}
	t.Fatalf("no map item data for map %d within %s", id, ExpectTimeout)
	return MapDataUpdate{}
}

func (c *Client) JoinWindow(t *testing.T) ([]protocol.ItemStack, [][]byte) {
	t.Helper()
	var passed [][]byte
	for packetID, data := range c.Packets(JoinTimeout) {
		c.T.Helper()
		switch packetID {
		case protocol.IDPlayContainerContent:
			r := protocol.NewReader(data)
			r.ReadVarInt() // Window ID
			r.ReadVarInt() // State ID
			slots := make([]protocol.ItemStack, 0, r.ReadVarInt())
			for cap(slots) > len(slots) {
				stack, ok := r.ReadSlot()
				if !ok {
					c.T.Fatalf("slot %d did not read back", len(slots))
				}
				slots = append(slots, stack)
			}
			if err := r.Err(); err != nil {
				c.T.Fatalf("set container content: %v", err)
			}
			return slots, passed
		case protocol.IDPlayMapData:
			passed = append(passed, data)
		}
	}
	c.T.Fatalf("no container content within %s", JoinTimeout)
	return nil, nil
}

func (c *Client) AwaitMapMarker(t *testing.T, id, typeID int32) MapDataUpdate {
	t.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		if packetID != protocol.IDPlayMapData {
			continue
		}
		update := ParseMapData(t, data)
		if update.id != id {
			continue
		}
		for _, icon := range update.Icons {
			if icon.TypeID == typeID {
				return update
			}
		}
	}
	t.Fatalf("no map item data for map %d with a type-%d marker within %s", id, typeID, ExpectTimeout)
	return MapDataUpdate{}
}

func (c *Client) AwaitMarkerAt(t *testing.T, id int32, match func(MapIcon) bool) MapDataUpdate {
	t.Helper()
	for packetID, data := range c.Packets(ExpectTimeout) {
		if packetID != protocol.IDPlayMapData {
			continue
		}
		update := ParseMapData(t, data)
		if update.id != id {
			continue
		}
		if slices.ContainsFunc(update.Icons, match) {
			return update
		}
	}
	t.Fatalf("no map item data for map %d with the wanted marker within %s", id, ExpectTimeout)
	return MapDataUpdate{}
}

func HoldItem(t *testing.T, c *Client, name string) {
	t.Helper()
	id, ok := registry.ItemID(name)
	if !ok {
		t.Fatalf("the item registry has no %s", name)
	}
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: id, Count: 1})
}

func ToolScene(t *testing.T, tool string) (*server.Server, *Client, *Client) {
	t.Helper()
	srv, connect := Start(t, SurvivalTestConfig())
	watcher := connect().Join("Watcher")
	actor := connect().Join("Actor")
	watcher.ExpectPlayerAdded("Actor")
	srv.StopTick()
	srv.GiveSlot("Actor", player.HotbarSlot, protocol.ItemStack{ItemID: ItemIDOrDie(t, tool), Count: 1})
	actor.Settle()
	watcher.Settle()
	return srv, actor, watcher
}

type ToolHeard struct {
	Sounds map[string]int
	Events map[int32][][3]int32
}

func HearTool(t *testing.T, c *Client) ToolHeard {
	t.Helper()
	h := ToolHeard{Sounds: map[string]int{}, Events: map[int32][][3]int32{}}
	c.SettleAndCollect(func(id int32, data []byte) {
		r := protocol.NewReader(data)
		switch id {
		case protocol.IDPlaySoundEffect:
			if sid := r.ReadVarInt(); sid > 0 {
				if name, ok := SoundEventName(sid - 1); ok && r.ReadVarInt() == protocol.SoundCategoryBlock {
					h.Sounds[name]++
				}
			}
		case protocol.IDPlayWorldEvent:
			ev := r.ReadI32()
			x, y, z := r.ReadPosition()
			h.Events[ev] = append(h.Events[ev], [3]int32{x, y, z})
		}
	})
	return h
}

func WaterBottle(t *testing.T) protocol.ItemStack {
	t.Helper()
	var value protocol.Buffer
	value.PutBool(true)
	value.PutVarInt(0)   // water
	value.PutBool(false) // no custom colour
	value.PutVarInt(0)   // no custom effects
	value.PutBool(false) // no custom name
	return protocol.ItemStack{
		ItemID: MustItemID(t, "minecraft:potion"), Count: 1,
		Raw: []protocol.RawComponent{
			{Type: protocol.DataComponentPotionContents, Data: value.Bytes()},
		},
	}
}

func GroundThePlayer(c *Client) {
	c.T.Helper()
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
}

func SwiftnessPotion(t *testing.T) protocol.ItemStack {
	t.Helper()
	var value protocol.Buffer
	value.PutBool(true)
	value.PutVarInt(13)
	value.PutBool(false) // no custom colour
	value.PutVarInt(0)   // no custom effects
	value.PutBool(false) // no custom name
	return protocol.ItemStack{
		ItemID: MustItemID(t, "minecraft:potion"), Count: 1,
		Raw: []protocol.RawComponent{
			{Type: protocol.DataComponentPotionContents, Data: value.Bytes()},
		},
	}
}

func ReadEntitySound(t *testing.T, data []byte) (name string, category, entityID int32, volume, pitch float32) {
	t.Helper()
	r := protocol.NewReader(data)
	switch sound := r.ReadVarInt(); sound {
	case 0:
		name = r.ReadString(32767)
		r.ReadBool() // the inline definition's fixed-range flag
	default:
		name, _ = SoundEventName(sound - 1)
	}
	category = r.ReadVarInt()
	entityID = r.ReadVarInt()
	volume, pitch = r.ReadF32(), r.ReadF32()
	if err := r.Err(); err != nil {
		t.Fatalf("decode entity sound effect packet: %v", err)
	}
	return name, category, entityID, volume, pitch
}

type BucketPourEffects struct {
	Sounds    []int32
	Particles int
	Slots     map[int16]protocol.ItemStack
}

func CollectBucketPourEffects(c *Client) BucketPourEffects {
	got := BucketPourEffects{Slots: map[int16]protocol.ItemStack{}}
	c.SettleAndCollect(func(id int32, data []byte) {
		r := protocol.NewReader(data)
		switch id {
		case protocol.IDPlaySoundEffect:
			got.Sounds = append(got.Sounds, r.ReadVarInt()-1)
		case protocol.IDPlayLevelParticles:
			got.Particles++
		case protocol.IDPlayContainerSlot:
			r.ReadVarInt() // window, the player's own
			r.ReadVarInt() // state ID
			slot := r.ReadI16()
			stack, _ := r.ReadSlot()
			got.Slots[slot] = stack
		}
	})
	return got
}

func CountSound(effects BucketPourEffects, sound int32) int {
	n := 0
	for _, s := range effects.Sounds {
		if s == sound {
			n++
		}
	}
	return n
}

func (c *Client) SystemChatContaining(srv *server.Server, n int, text string) ([]byte, bool) {
	c.T.Helper()
	var found []byte
	c.ReadTicks(srv, n, func(id int32, data []byte) bool {
		if id == protocol.IDPlaySystemChat && bytes.Contains(data, []byte(text)) {
			found = data
		}
		return found != nil
	})
	return found, found != nil
}

func (c *Client) SawSystemChatWithin(srv *server.Server, n int, text string) bool {
	c.T.Helper()
	_, ok := c.SystemChatContaining(srv, n, text)
	return ok
}
