package servertest

import (
	"bytes"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func AnchorStateOf(charges int) uint16 {
	state, ok := registry.FindState("minecraft:respawn_anchor",
		map[string]string{"charges": strconv.Itoa(charges)})
	if !ok {
		panic("no respawn anchor state with " + strconv.Itoa(charges) + " charges")
	}
	return state
}

func ExpectAnchorCharges(t *testing.T, srv *server.Server, dimension string, x, y, z int32, want int) {
	t.Helper()
	state := srv.BlockAt(x, y, z)
	if dimension != "" {
		state = srv.BlockInDimension(dimension, x, y, z)
	}
	if name, props := StateProps(state); name != "minecraft:respawn_anchor" || props["charges"] != strconv.Itoa(want) {
		gotName, gotProps := name, props["charges"]
		if gotName != "minecraft:respawn_anchor" {
			t.Fatalf("block at (%d,%d,%d) is %q, want the anchor", x, y, z, gotName)
		}
		t.Errorf("anchor at (%d,%d,%d) holds %q charges, want %d", x, y, z, gotProps, want)
	}
}

func (c *Client) UseBlockWith(hand, x, y, z int32) {
	c.T.Helper()
	c.Send(protocol.IDPlayUseItemOn, func(b *protocol.Buffer) {
		b.PutVarInt(hand)
		b.PutPosition(x, y, z)
		b.PutVarInt(protocol.FaceTop)
		b.PutF32(0.5)
		b.PutF32(0.5)
		b.PutF32(0.5)
		b.PutBool(false)
		b.PutBool(false)
		b.PutVarInt(1)
	})
}

func (c *Client) ExpectAnchorDeplete(x, y, z int32) {
	c.T.Helper()
	soundID, ok := registry.SoundEventID("minecraft:block.respawn_anchor.deplete")
	if !ok {
		c.T.Fatal("the sound registry has no respawn anchor deplete")
	}
	if !c.Pump(ExpectTimeout, nil, func(id int32, data []byte) bool {
		if id != protocol.IDPlaySoundEffect {
			return false
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != soundID+1 || r.ReadVarInt() != protocol.SoundCategoryBlock {
			return false
		}
		if r.ReadI32() != x*8 || r.ReadI32() != y*8 || r.ReadI32() != z*8 {
			return false
		}
		volume, pitch := r.ReadF32(), r.ReadF32()
		return volume == 1 && pitch == 1
	}) {
		c.T.Fatal("the anchor's spent charge never sounded for the fresh body")
	}
}

func (c *Client) ExpectNoAnchorDeplete() {
	c.T.Helper()
	soundID, ok := registry.SoundEventID("minecraft:block.respawn_anchor.deplete")
	if !ok {
		c.T.Fatal("the sound registry has no respawn anchor deplete")
	}
	saw := false
	if !c.Pump(ExpectTimeout, nil, func(id int32, data []byte) bool {
		if id == protocol.IDPlaySoundEffect && protocol.NewReader(data).ReadVarInt() == soundID+1 {
			saw = true
		}
		return id == protocol.IDPlayChunkBatchFinished
	}) {
		c.T.Fatal("the credits' arrival never completed")
	}
	if saw {
		c.T.Error("the credits' respawn sounded the anchor deplete, want none: no charge was spent")
	}
}

type OptionalEffect struct {
	Present bool
	Effect  int32
}

func (w *WindowedClient) ChooseBeaconEffects(primary, secondary OptionalEffect) {
	w.T.Helper()
	w.Send(protocol.IDPlaySetBeaconIn, func(b *protocol.Buffer) {
		for _, choice := range []OptionalEffect{primary, secondary} {
			b.PutBool(choice.Present)
			if choice.Present {
				b.PutVarInt(choice.Effect)
			}
		}
	})
}

func BedStateName(color, part, facing string) uint16 {
	id, ok := registry.FindState("minecraft:"+color+"_bed", map[string]string{
		"part":     part,
		"facing":   facing,
		"occupied": "false",
	})
	if !ok {
		panic("no such bed state")
	}
	return id
}

func StateProps(state uint16) (string, map[string]string) {
	name, _, ok := registry.BlockStateName(state)
	if !ok {
		return "", nil
	}
	return name, maps.Clone(registry.StateProps(state))
}

func ExpectBlockNamed(t *testing.T, srv *server.Server, x, y, z int32, name string, want map[string]string) {
	t.Helper()
	state := srv.BlockAt(x, y, z)
	gotName, props := StateProps(state)
	if gotName != name {
		t.Fatalf("block at (%d,%d,%d) is %q, want %q", x, y, z, gotName, name)
	}
	for k, v := range want {
		if props[k] != v {
			t.Errorf("block at (%d,%d,%d) has %s=%q, want %q", x, y, z, k, props[k], v)
		}
	}
}

func SystemChatPayload(key string, overlay bool, args ...protocol.Text) []byte {
	var b protocol.Buffer
	b.PutText(protocol.Text{Translate: key, With: args})
	b.PutBool(overlay)
	return b.Bytes()
}

func (c *Client) StandAt(x, y, z float64, yaw float32) {
	c.T.Helper()
	c.Send(protocol.IDPlayPositionAndRotation, func(b *protocol.Buffer) {
		b.PutF64(x)
		b.PutF64(y)
		b.PutF64(z)
		b.PutF32(yaw)
		b.PutF32(0)
		b.PutU8(0x01) // on the ground
	})
}

func (c *Client) ExpectSystemChat(key string, overlay bool, args ...protocol.Text) {
	c.T.Helper()
	want := SystemChatPayload(key, overlay, args...)
	for id, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if id == protocol.IDPlaySystemChat {
			if !bytes.Equal(data, want) {
				c.T.Fatalf("system chat is % X, want % X (key %q, overlay %v)", data, want, key, overlay)
			}
			return
		}
	}
	c.T.Fatalf("system chat %q (overlay %v) never arrived", key, overlay)
}

func (c *Client) SystemChatsBeforeSettle() [][]byte {
	c.T.Helper()
	c.Send(protocol.IDPlayPingRequest, func(b *protocol.Buffer) { b.PutI64(1) })
	var chats [][]byte
	see := func(id int32, data []byte) bool {
		if id == protocol.IDPlaySystemChat {
			chats = append(chats, data)
		}
		return id == protocol.IDPlayPingResponse
	}
	if !c.Pump(ExpectTimeout, nil, see) {
		c.T.Fatal("the settle ping was never answered")
	}
	deadline := time.Now().Add(ExpectTimeout)
	for time.Now().Before(deadline) && c.Pump(100*time.Millisecond, nil, func(id int32, data []byte) bool {
		see(id, data)
		return true
	}) {
	}
	return chats
}

func ExpectOneDroppedItem(t *testing.T, srv *server.Server, name string) server.TestItem {
	t.Helper()
	items := srv.ItemsInDimension(world.DimensionName)
	var found []server.TestItem
	for _, it := range items {
		if it.Item == name {
			found = append(found, it)
		}
	}
	if len(items) != 1 || len(found) != 1 {
		t.Fatalf("the world holds %d item entities (%d of %s), want exactly one %s",
			len(items), len(found), name, name)
	}
	return found[0]
}

func ExpectNoDroppedItems(t *testing.T, srv *server.Server) {
	t.Helper()
	if items := srv.ItemsInDimension(world.DimensionName); len(items) != 0 {
		t.Fatalf("the world holds %d item entities, want none: %v", len(items), items)
	}
}

func (c *Client) ExpectBlockBeforeEntityData(srv *server.Server, n int, cell [3]int32) {
	c.T.Helper()
	changed := false
	for range n {
		dataAfter := false
		c.ReadTicks(srv, 1, func(id int32, data []byte) bool {
			switch id {
			case protocol.IDPlayBlockUpdate, protocol.IDPlaySectionBlocks:
				for _, ch := range BlockChangesIn(c.T, id, data) {
					changed = changed || [3]int32{ch.X, ch.Y, ch.Z} == cell
				}
			case protocol.IDPlayBlockEntityData:
				x, y, z := protocol.NewReader(data).ReadPosition()
				if [3]int32{x, y, z} == cell {
					if !changed {
						c.T.Errorf("Block Entity Data at %v arrived before its block change", cell)
					}
					dataAfter = changed
				}
			}
			return false
		})
		if changed {
			if !dataAfter {
				c.T.Errorf("no Block Entity Data followed the block change at %v", cell)
			}
			return
		}
	}
	c.T.Fatalf("no block change at %v within %d ticks", cell, n)
}

type BlockChange struct {
	X, Y, Z int32
	State   uint16
}

func BlockChangesIn(t *testing.T, id int32, data []byte) []BlockChange {
	t.Helper()
	r := protocol.NewReader(data)
	switch id {
	case protocol.IDPlayBlockUpdate:
		x, y, z := r.ReadPosition()
		out := []BlockChange{{x, y, z, uint16(r.ReadVarInt())}}
		if err := r.Err(); err != nil {
			t.Fatalf("block update: %v", err)
		}
		return out
	case protocol.IDPlaySectionBlocks:
		packed := r.ReadI64()
		sx, sz, sy := int32(packed>>42), int32(packed<<22>>42), int32(packed<<44>>44)
		var out []BlockChange
		for range r.ReadVarInt() {
			e := r.ReadVarLong()
			out = append(out, BlockChange{sx<<4 | int32(e>>8&15), sy<<4 | int32(e&15), sz<<4 | int32(e>>4&15), uint16(e >> 12)})
		}
		if err := r.Err(); err != nil {
			t.Fatalf("section blocks: %v", err)
		}
		return out
	}
	return nil
}

func (c *Client) takeCell(id int32, data []byte, match func(BlockChange) bool) (BlockChange, bool) {
	c.T.Helper()
	cells := BlockChangesIn(c.T, id, data)
	for i, cell := range cells {
		if !match(cell) {
			continue
		}
		var rest []PushedPacket
		for _, later := range cells[i+1:] {
			var b protocol.Buffer
			b.PutPosition(later.X, later.Y, later.Z)
			b.PutVarInt(int32(later.State))
			rest = append(rest, PushedPacket{Id: protocol.IDPlayBlockUpdate, Data: b.Bytes()})
		}
		c.Unread(rest...)
		return cell, true
	}
	return BlockChange{}, false
}

var blockUpdateNoise = Background.Or(EntityMoves).With(
	protocol.IDPlayAckBlockChange, protocol.IDPlayEntityMetadata, protocol.IDPlaySetEntityMotion,
	protocol.IDPlaySoundEffect, protocol.IDPlaySystemChat, protocol.IDPlayWorldEvent)

func (c *Client) ExpectBlockUpdate() BlockChange {
	c.T.Helper()
	var kept []PushedPacket
	defer func() { c.Unread(kept...) }()
	for gotID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if blockUpdateNoise.Has(gotID) {
			continue
		}
		switch gotID {
		case protocol.IDPlayBlockUpdate:
			r := protocol.NewReader(data)
			x, y, z := r.ReadPosition()
			state := uint16(r.ReadVarInt())
			if err := r.Err(); err != nil {
				c.T.Fatalf("block update: %v", err)
			}
			if r.Remaining() != 0 {
				c.T.Errorf("block update has %d bytes left over", r.Remaining())
			}
			return BlockChange{x, y, z, state}
		case protocol.IDPlaySectionBlocks:
			cell, ok := c.takeCell(gotID, data, func(BlockChange) bool { return true })
			if !ok {
				c.T.Fatalf("section blocks update carries no cell")
			}
			return cell
		case protocol.IDPlayBlockAction:
			kept = append(kept, PushedPacket{Id: gotID, Data: data})
		case protocol.IDPlayEntityAnimation, protocol.IDPlaySwingAnimation:
			kept = append(kept, PushedPacket{Id: gotID, Data: data})
		case protocol.IDPlayEntityEquipment:
			kept = append(kept, PushedPacket{Id: gotID, Data: data})
		default:
			c.T.Fatalf("unexpected packet 0x%02X while waiting for block update", gotID)
		}
	}
	c.T.Fatalf("read block update: nothing came within %s", ExpectTimeout)
	return BlockChange{}
}

var blockAckNoise = Background.Or(ChunkStream).Or(EntityMoves).With(
	protocol.IDPlayBlockEntityData, protocol.IDPlayBossEvent, protocol.IDPlayContainerSlot,
	protocol.IDPlayEntityAnimation, protocol.IDPlayEntityEquipment,
	protocol.IDPlayPlayerInfoUpdate, protocol.IDPlaySetEntityMotion, protocol.IDPlaySetHealth,
	protocol.IDPlaySoundEffect, protocol.IDPlaySwingAnimation, protocol.IDPlaySystemChat,
	protocol.IDPlayWorldEvent)

func (c *Client) ExpectBlockAck() int32 {
	c.T.Helper()
	var kept []PushedPacket
	defer func() { c.Unread(kept...) }()
	spawned := map[int32]bool{}
	for gotID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if blockAckNoise.Has(gotID) {
			continue
		}
		switch gotID {
		case protocol.IDPlayBlockUpdate, protocol.IDPlaySectionBlocks:
			kept = append(kept, PushedPacket{Id: gotID, Data: data})
		case protocol.IDPlaySpawnEntity, protocol.IDPlayEntityMetadata:
			id := protocol.NewReader(data).ReadVarInt()
			if gotID == protocol.IDPlaySpawnEntity && ParseItemSpawn(data).EntityID != 0 {
				spawned[id] = true
			}
			if spawned[id] {
				kept = append(kept, PushedPacket{Id: gotID, Data: data})
			}
		case protocol.IDPlayBlockAction:
			kept = append(kept, PushedPacket{Id: gotID, Data: data})
		case protocol.IDPlayAckBlockChange:
			r := protocol.NewReader(data)
			seq := r.ReadVarInt()
			if err := r.Err(); err != nil {
				c.T.Fatalf("block ack: %v", err)
			}
			if r.Remaining() != 0 {
				c.T.Errorf("block ack has %d bytes left over", r.Remaining())
			}
			return seq
		default:
			c.T.Fatalf("unexpected packet 0x%02X while waiting for block ack", gotID)
		}
	}
	c.T.Fatalf("read block ack: nothing came within %s", ExpectTimeout)
	return 0
}

var blockSettleNoise = Background.Or(EntityMoves).With(
	protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment, protocol.IDPlaySetEntityMotion,
	protocol.IDPlaySoundEffect, protocol.IDPlayWorldEvent)

func (c *Client) ExpectBlockChange() BlockChange {
	c.T.Helper()
	var update BlockChange
	gotUpdate, gotAck, repeated := false, false, false
	var seen [][3]int32
	spawned := map[int32]bool{}
	for gotID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if blockSettleNoise.Has(gotID) {
			continue
		}
		switch gotID {
		case protocol.IDPlayBlockUpdate:
			r := protocol.NewReader(data)
			x, y, z := r.ReadPosition()
			got := BlockChange{x, y, z, uint16(r.ReadVarInt())}
			again := slices.Contains(seen, [3]int32{x, y, z})
			seen = append(seen, [3]int32{x, y, z})
			if !gotUpdate || (again && !repeated) {
				update, gotUpdate, repeated = got, true, again
			}
		case protocol.IDPlayAckBlockChange:
			gotAck = true
		case protocol.IDPlaySpawnEntity, protocol.IDPlayEntityMetadata:
			id := protocol.NewReader(data).ReadVarInt()
			if gotID == protocol.IDPlaySpawnEntity && ParseItemSpawn(data).EntityID != 0 {
				spawned[id] = true
			}
			if !spawned[id] {
				c.T.Fatalf("unexpected packet 0x%02X while waiting for block change", gotID)
			}
		default:
			c.T.Fatalf("unexpected packet 0x%02X while waiting for block change", gotID)
		}
		if gotUpdate && gotAck {
			return update
		}
	}
	c.T.Fatalf("no block change within %s (update %v, ack %v)", ExpectTimeout, gotUpdate, gotAck)
	return update
}

func (c *Client) ExpectUseEchoes(x, y, z int32, face int32) [2]uint16 {
	c.T.Helper()
	off := protocol.FaceOffset[face]
	var first, second BlockChange
	haveFirst := false
	for {
		got := c.ExpectBlockUpdate()
		if !haveFirst {
			if got.X != x || got.Y != y || got.Z != z {
				continue
			}
			first = got
			haveFirst = true
			continue
		}
		if got.X != x+off[0] || got.Y != y+off[1] || got.Z != z+off[2] {
			continue
		}
		second = got
		break
	}
	return [2]uint16{first.State, second.State}
}

func (c *Client) BreakBlock(x, y, z int32) {
	c.T.Helper()
	c.StartDigging(x, y, z)
	c.StopDigging(x, y, z)
}

func (c *Client) StopDigging(x, y, z int32) {
	c.T.Helper()
	c.Send(protocol.IDPlayPlayerAction, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.PlayerActionFinishedDigging)
		b.PutPosition(x, y, z)
		b.PutI8(0)     // face: -Y, a placeholder the vanilla server does not use here
		b.PutVarInt(1) // sequence
	})
}

func (c *Client) PlaceBlock(x, y, z, face int32) {
	c.T.Helper()
	c.PlaceBlockAt(x, y, z, face, 0.5)
}

func (c *Client) PlaceBlockAt(x, y, z, face int32, cursorY float32) {
	c.T.Helper()
	c.PlaceBlockAtCursor(x, y, z, face, 0.5, cursorY, 0.5)
}

func (c *Client) PlaceBlockAtCursor(x, y, z, face int32, cursorX, cursorY, cursorZ float32) {
	c.T.Helper()
	c.Send(protocol.IDPlayUseItemOn, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.HandMain)
		b.PutPosition(x, y, z)
		b.PutVarInt(face)
		b.PutF32(cursorX)
		b.PutF32(cursorY)
		b.PutF32(cursorZ)
		b.PutBool(false) // inside block
		b.PutBool(false) // world border hit
		b.PutVarInt(1)   // sequence
	})
}

func (c *Client) FacePlayer(x, y, z float64, yaw, pitch float32) {
	c.T.Helper()
	c.Send(protocol.IDPlayPositionAndRotation, func(b *protocol.Buffer) {
		b.PutF64(x)
		b.PutF64(y)
		b.PutF64(z)
		b.PutF32(yaw)
		b.PutF32(pitch)
		b.PutU8(0x01) // on the ground
	})
}

func PrepareGameMasterPlacement(c *Client) {
	c.T.Helper()
	c.MoveToGround(4.5, 64, 6.5, true)
	c.FacePlayer(4.5, 64, 6.5, 180, 0)
	c.Settle()
}

func AdventureScene(t *testing.T) (*server.Server, *Client, *Client) {
	t.Helper()
	cfg := SurvivalTestConfig()
	cfg.GameMode = "adventure"
	srv, connect := Start(t, cfg)
	watcher := connect().Join("Watcher")
	actor := connect().Join("Actor")
	watcher.ExpectPlayerAdded("Actor")
	srv.StopTick()
	actor.Settle()
	watcher.Settle()
	return srv, actor, watcher
}

func (c *Client) ExpectNoSlotCorrection(srv *server.Server) {
	c.T.Helper()
	c.ExpectNoneWithinTicks(srv, QuietTicks, PacketIs(protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment))
}

var lightNoise = EntityMoves.Or(BlockChanges).With(
	protocol.IDPlayAckBlockChange,
	protocol.IDPlayEntityAnimation,
	protocol.IDPlayLevelParticles,
	protocol.IDPlaySoundEffect,
	protocol.IDPlaySwingAnimation,
	protocol.IDPlaySystemChat,
	protocol.IDPlayUpdateTime,
	protocol.IDPlayWorldEvent)

func (c *Client) ExpectLightUpdate() {
	c.T.Helper()
	for gotID, _ := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if lightNoise.Has(gotID) {
			continue
		}
		switch gotID {
		case protocol.IDPlayUpdateLight:
			return
		default:
			c.T.Fatalf("unexpected packet 0x%02X while waiting for the light update", gotID)
		}
	}
	c.T.Fatalf("no update light arrived within %s", ExpectTimeout)
}

var boneMealNoise = Background.Or(ChunkStream).Or(EntityMoves).Or(BlockChanges).With(
	protocol.IDPlayEntityAnimation,
	protocol.IDPlayLevelParticles,
	protocol.IDPlaySoundEffect,
	protocol.IDPlaySwingAnimation,
	protocol.IDPlaySystemChat)

func (c *Client) ExpectBoneMealLanded(srv *server.Server, x, y, z int32) int32 {
	c.T.Helper()
	srv.FlushBlockAcks()
	gotEvent, gotAck := false, false
	seq := int32(-1)
	for gotID, data := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if boneMealNoise.Has(gotID) {
			continue
		}
		switch gotID {
		case protocol.IDPlayWorldEvent:
			r := protocol.NewReader(data)
			if event := r.ReadI32(); event == protocol.WorldEventBonemeal {
				ex, ey, ez := r.ReadPosition()
				if ex != x || ey != y || ez != z {
					c.T.Fatalf("the bone meal event played at (%d, %d, %d), want (%d, %d, %d)", ex, ey, ez, x, y, z)
				}
				gotEvent = true
			}
		case protocol.IDPlayAckBlockChange:
			seq = protocol.NewReader(data).ReadVarInt()
			gotAck = true
		default:
			c.T.Fatalf("unexpected packet 0x%02X while waiting for the bone meal event", gotID)
		}
		if gotEvent && gotAck {
			return seq
		}
	}
	c.T.Fatalf("the bone meal event did not arrive within %s (event %v, ack %v)", ExpectTimeout, gotEvent, gotAck)
	return seq
}

func (c *Client) UseBlockSeq(x, y, z int32, face, seq int32) {
	c.T.Helper()
	c.Send(protocol.IDPlayUseItemOn, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.HandMain)
		b.PutPosition(x, y, z)
		b.PutVarInt(face)
		b.PutF32(0.5)
		b.PutF32(0.5)
		b.PutF32(0.5)
		b.PutBool(false)
		b.PutBool(false)
		b.PutVarInt(seq)
	})
}

type BreakWire struct {
	Events         map[int32]int
	BlockEventSeen bool
	BlockEventData uint16
	Drops          []protocol.ItemStack
	Spawns         []int32
	Air            bool
}

func (c *Client) ReadBreak(x, y, z int32, done func(BreakWire) bool) BreakWire {
	c.T.Helper()
	out := BreakWire{Events: map[int32]int{}}
	awaiting := map[int32]bool{}
	c.Pump(ExpectTimeout, nil, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayWorldEvent:
			r := protocol.NewReader(data)
			event := r.ReadI32()
			r.ReadPosition()
			eventData := r.ReadI32()
			out.Events[event]++
			if event == protocol.WorldEventBlockBreak {
				out.BlockEventSeen = true
				out.BlockEventData = uint16(eventData)
			}
		case protocol.IDPlaySpawnEntity:
			entityID, entityType := SpawnEntityHead(data)
			out.Spawns = append(out.Spawns, entityType)
			if entityType == protocol.EntityTypeItem {
				awaiting[entityID] = true
			}
		case protocol.IDPlayEntityMetadata:
			r := protocol.NewReader(data)
			entityID := r.ReadVarInt()
			if !awaiting[entityID] {
				return false
			}
			delete(awaiting, entityID)
			if r.ReadU8() != protocol.MetadataIndexItemSlot || r.ReadVarInt() != protocol.MetadataSlot {
				return false
			}
			stack, _ := r.ReadSlot()
			out.Drops = append(out.Drops, stack)
		case protocol.IDPlayBlockUpdate, protocol.IDPlaySectionBlocks:
			for _, ch := range BlockChangesIn(c.T, id, data) {
				if ch.X == x && ch.Y == y && ch.Z == z && ch.State == 0 {
					out.Air = true
				}
			}
		}
		return done(out)
	})
	return out
}

var DigTarget = [3]int32{2, 64, 0}

func Digger(t *testing.T, stack protocol.ItemStack, block string, props map[string]string, onGround bool) (*server.Server, *Client) {
	t.Helper()
	return DiggerIn(t, SurvivalConfig(), stack, block, props, onGround)
}

func DiggerIn(t *testing.T, cfg *config.Config, stack protocol.ItemStack, block string, props map[string]string, onGround bool) (*server.Server, *Client) {
	t.Helper()
	srv, c := Join(t, cfg, "Digger")
	c.MoveToGround(0.5, 64, 0.5, onGround)
	if !stack.Empty() {
		srv.GiveSlot("Digger", player.HotbarSlot, stack)
		RunTicks(t, srv, 1)
	}
	state, ok := registry.FindState(block, props)
	if !ok {
		t.Fatalf("no %s state with %v", block, props)
	}
	if !srv.SetBlock(DigTarget[0], DigTarget[1], DigTarget[2], state) {
		t.Fatalf("could not stand the %s", block)
	}
	c.Settle()
	return srv, c
}

type StepClock struct {
	mu      sync.Mutex
	now     time.Time
	stepped chan struct{}
}

func NewStepClock() *StepClock {
	return &StepClock{
		now:     time.Unix(1_000_000, 0),
		stepped: make(chan struct{}, 1),
	}
}

func (c *StepClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *StepClock) Wait(t time.Time, done <-chan struct{}) bool {
	for {
		c.mu.Lock()
		behind := t.After(c.now)
		c.mu.Unlock()
		if !behind {
			return true
		}
		select {
		case <-c.stepped:
		case <-done:
			return false
		}
	}
}

func (c *StepClock) Step() {
	c.mu.Lock()
	c.now = c.now.Add(time.Second / 20)
	c.mu.Unlock()
	select {
	case c.stepped <- struct{}{}:
	default: // a wake is already waiting
	}
}

func StepTicks(t *testing.T, srv *server.Server, clock *StepClock, n int) {
	t.Helper()
	for range n {
		ended := srv.TickEnded()
		clock.Step()
		awaitEnd(t, ended)
	}
}

func (c *Client) CancelDigging(x, y, z int32) {
	c.T.Helper()
	c.Send(protocol.IDPlayPlayerAction, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.PlayerActionCancelledDigging)
		b.PutPosition(x, y, z)
		b.PutI8(0)     // face
		b.PutVarInt(2) // sequence
	})
}

func ExpectAir(t *testing.T, srv *server.Server, cells ...[3]int32) {
	t.Helper()
	for _, p := range cells {
		if state := srv.BlockAt(p[0], p[1], p[2]); state != 0 {
			name, props := StateProps(state)
			t.Errorf("(%d,%d,%d) holds %s %v, want air", p[0], p[1], p[2], name, props)
		}
	}
}

func LadderState(t *testing.T, facing string) uint16 {
	t.Helper()
	state, ok := registry.FindState("minecraft:ladder", map[string]string{
		"facing": facing, "waterlogged": "false",
	})
	if !ok {
		t.Fatalf("the registry has no ladder facing %s", facing)
	}
	return state
}

func (c *Client) ExpectPlaceSound(t *testing.T, sound string, x, y, z int32) {
	t.Helper()
	data := c.ExpectPlay(protocol.IDPlaySoundEffect)
	for IsPlayerMovementSound(data) {
		data = c.ExpectPlay(protocol.IDPlaySoundEffect)
	}
	r := protocol.NewReader(data)
	if id, ok := registry.SoundEventID(sound); !ok || r.ReadVarInt() != id+1 {
		t.Errorf("the placement's sound was not %s", sound)
		return
	}
	if got := r.ReadVarInt(); got != protocol.SoundCategoryBlock {
		t.Errorf("place sound category = %d, want %d (block)", got, protocol.SoundCategoryBlock)
	}
	if sx, sy, sz := r.ReadI32(), r.ReadI32(), r.ReadI32(); sx != x*8+4 || sy != y*8+4 || sz != z*8+4 {
		t.Errorf("place sound at (%d,%d,%d) eighths, want the middle of (%d,%d,%d)", sx, sy, sz, x, y, z)
	}
}

func (c *Client) UseBlockWithHand(hand, x, y, z int32) {
	c.T.Helper()
	c.Send(protocol.IDPlayUseItemOn, func(b *protocol.Buffer) {
		b.PutVarInt(hand)
		b.PutPosition(x, y, z)
		b.PutVarInt(protocol.FaceTop)
		b.PutF32(0.5)
		b.PutF32(0.5)
		b.PutF32(0.5)
		b.PutBool(false)
		b.PutBool(false)
		b.PutVarInt(1)
	})
}

func (c *Client) PlaceBlockFromInside(x, y, z, face int32, inside bool) {
	c.T.Helper()
	c.Send(protocol.IDPlayUseItemOn, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.HandMain)
		b.PutPosition(x, y, z)
		b.PutVarInt(face)
		b.PutF32(0.5)
		b.PutF32(0.5)
		b.PutF32(0.5)
		b.PutBool(inside)
		b.PutBool(false) // world border hit
		b.PutVarInt(1)   // sequence
	})
}

func GiveHeldItem(c *Client, item string) {
	c.T.Helper()
	id, ok := registry.ItemID(item)
	if !ok {
		c.T.Fatalf("no such item: %s", item)
	}
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: id, Count: 1})
	c.Settle()
}

var signNoise = Background.Or(ChunkStream).Or(EntityMoves).Or(BlockChanges).With(
	protocol.IDPlayAckBlockChange,
	protocol.IDPlayBlockEntityData,
	protocol.IDPlayContainerContent,
	protocol.IDPlayContainerSlot,
	protocol.IDPlayEntityMetadata,
	protocol.IDPlayHeldItem,
	protocol.IDPlayPickupItem,
	protocol.IDPlayRemoveEntities,
	protocol.IDPlaySetCursorItem,
	protocol.IDPlaySetEntityMotion,
	protocol.IDPlaySoundEffect,
	protocol.IDPlaySpawnEntity,
	protocol.IDPlaySyncPosition,
	protocol.IDPlayWorldEvent)

func (c *Client) AwaitOpenSignEditor() (x, y, z int32, front bool) {
	c.T.Helper()
	for id, raw := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if signNoise.Has(id) {
			continue
		}
		switch id {
		case protocol.IDPlayOpenSignEditor:
			r := protocol.NewReader(raw)
			x, y, z = r.ReadPosition()
			front = r.ReadBool()
			if err := r.Err(); err != nil {
				c.T.Fatalf("open sign editor: %v", err)
			}
			return x, y, z, front
		default:
			c.T.Fatalf("got packet 0x%02X while waiting for the sign editor, want 0x%02X", id, protocol.IDPlayOpenSignEditor)
		}
	}
	c.T.Fatalf("open sign editor did not arrive within %s", ExpectTimeout)
	return 0, 0, 0, false
}

func (c *Client) SendSignUpdate(x, y, z int32, front bool, lines [4]string) {
	c.T.Helper()
	c.Send(protocol.IDPlaySignUpdateIn, func(b *protocol.Buffer) {
		b.PutPosition(x, y, z)
		for _, line := range lines {
			b.PutString(line)
		}
		slot := int32(0)
		if front {
			slot = 1
		}
		b.PutVarInt(slot)
	})
}

var clickNoise = Background.Or(EntityMoves).Or(BlockChanges).With(
	protocol.IDPlayAckBlockChange, protocol.IDPlayBlockEntityData, protocol.IDPlayEntityMetadata,
	protocol.IDPlaySetEntityMotion, protocol.IDPlaySpawnEntity)

var soundNoise = clickNoise.With(protocol.IDPlayWorldEvent)

func (c *Client) AwaitSoundName() string {
	c.T.Helper()
	for id, raw := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if soundNoise.Has(id) {
			continue
		}
		switch id {
		case protocol.IDPlaySoundEffect:
			if IsPlayerMovementSound(raw) {
				continue
			}
			r := protocol.NewReader(raw)
			name, ok := SoundEventName(r.ReadVarInt() - 1)
			if !ok {
				c.T.Fatal("a sound effect outside the registry")
			}
			return name
		default:
			c.T.Fatalf("got packet 0x%02X while waiting for a sound, want 0x%02X", id, protocol.IDPlaySoundEffect)
		}
	}
	c.T.Fatalf("no sound within %s", ExpectTimeout)
	return ""
}

func IsPlayerMovementSound(data []byte) bool {
	r := protocol.NewReader(data)
	id := r.ReadVarInt()
	if id == 0 {
		return false
	}
	name, _ := SoundEventName(id - 1)
	if r.ReadVarInt() != protocol.SoundCategoryPlayer {
		return false
	}
	return strings.HasSuffix(name, ".step") || name == "minecraft:block.amethyst_block.chime" ||
		strings.HasPrefix(name, "minecraft:entity.player.swim") ||
		strings.HasPrefix(name, "minecraft:entity.player.splash")
}

func ReadWorldEvent(t testing.TB, data []byte) (event, x, y, z, d int32) {
	t.Helper()
	r := protocol.NewReader(data)
	event = r.ReadI32()
	x, y, z = r.ReadPosition()
	d = r.ReadI32()
	if err := r.Err(); err != nil {
		t.Fatalf("world event: %v", err)
	}
	return event, x, y, z, d
}

func UnpackPosDiff(x, y, z, packed, rx, ry, rz int32) [3]int32 {
	return [3]int32{x + (packed>>16&0xFF - rx), y + (packed>>8&0xFF - ry), z + (packed&0xFF - rz)}
}

var worldEventNoise = clickNoise.With(protocol.IDPlaySoundEffect)

func (c *Client) AwaitWorldEvent(want int32) (x, y, z, data int32) {
	c.T.Helper()
	for id, raw := range c.Packets(ExpectTimeout) {
		c.T.Helper()
		if worldEventNoise.Has(id) {
			continue
		}
		switch id {
		case protocol.IDPlayWorldEvent:
			r := protocol.NewReader(raw)
			if got := r.ReadI32(); got != want {
				c.T.Fatalf("world event %d, want %d", got, want)
			}
			x, y, z = r.ReadPosition()
			data = r.ReadI32()
			if err := r.Err(); err != nil {
				c.T.Fatalf("world event: %v", err)
			}
			return x, y, z, data
		default:
			c.T.Fatalf("got packet 0x%02X while waiting for world event %d", id, want)
		}
	}
	c.T.Fatalf("world event %d did not arrive within %s", want, ExpectTimeout)
	return 0, 0, 0, 0
}

func PartialProfileValue(name string) []byte {
	var value protocol.Buffer
	value.PutBool(false)
	value.PutBool(true) // Name
	value.PutString(name)
	value.PutBool(false) // Id
	value.PutVarInt(0)   // properties
	value.PutBool(false)
	value.PutBool(false)
	value.PutBool(false)
	value.PutBool(false)
	return value.Bytes()
}

func SupportState(t *testing.T, name string, props map[string]string) uint16 {
	t.Helper()
	state, ok := registry.FindState(name, props)
	if !ok {
		t.Fatalf("the registry has no %s %v", name, props)
	}
	return state
}

func AttachActor(t *testing.T) (*server.Server, *Client) {
	t.Helper()
	srv, c := Join(t, BlockTestConfig(), "Actor", OpsListing(t, "Actor"))
	return srv, c
}

func PlaceFrom(c *Client, item string, x, z int32, yaw float32, bx, by, bz, face int32) {
	c.T.Helper()
	id, _ := registry.ItemID(item)
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: id, Count: 1})
	c.MoveToGround(float64(x)+0.5, 64, float64(z)+0.5, true)
	c.FacePlayer(float64(x)+0.5, 64, float64(z)+0.5, yaw, 0)
	c.Settle()
	c.PlaceBlock(bx, by, bz, face)
	c.Settle()
}

func AwaitDroppedStack(t *testing.T, c *Client) int32 {
	t.Helper()
	item := int32(-1)
	for id, data := range c.Packets(10 * time.Second) {
		r := protocol.NewReader(data)
		switch id {
		case protocol.IDPlaySpawnEntity:
			eid := r.ReadVarInt()
			r.ReadUUID()
			if r.ReadVarInt() == protocol.EntityTypeItem {
				item = eid
			}
		case protocol.IDPlayEntityMetadata:
			if item < 0 || r.ReadVarInt() != item {
				continue
			}
			r.ReadU8()
			r.ReadVarInt()
			if stack, ok := r.ReadSlot(); ok {
				return stack.ItemID
			}
		}
	}
	t.Fatal("no item dropped")
	return 0
}

func Setblock(t *testing.T, c *Client, x, y, z int32, block string) {
	t.Helper()
	sx, sy, sz := strconv.Itoa(int(x)), strconv.Itoa(int(y)), strconv.Itoa(int(z))
	c.ChatCommand("setblock " + sx + " " + sy + " " + sz + " " + block)
	AwaitCommandFeedback(t, c, "commands.setblock.success", sx, sy, sz)
}

func RemoveAndAwaitDrop(t *testing.T, c *Client, x, y, z int32) int32 {
	t.Helper()
	c.ChatCommand("setblock " + strconv.Itoa(int(x)) + " " + strconv.Itoa(int(y)) + " " + strconv.Itoa(int(z)) + " air")
	return AwaitDroppedStack(t, c)
}

func BigDripleafState(t *testing.T, name, facing string, waterlogged bool) uint16 {
	t.Helper()
	s, ok := registry.FindState(name, map[string]string{
		"facing":      facing,
		"waterlogged": strconv.FormatBool(waterlogged),
	})
	if !ok {
		t.Fatalf("FindState %s facing=%s waterlogged=%v: not found", name, facing, waterlogged)
	}
	return s
}

type SoundSee struct {
	Sound         int32
	Category      int32
	X, Y, Z       int32
	Volume, Pitch float32
}

func (s *SoundSee) ReadSoundSee(t *testing.T, data []byte) {
	t.Helper()
	r := protocol.NewReader(data)
	s.Sound, s.Category = r.ReadVarInt(), r.ReadVarInt()
	s.X, s.Y, s.Z = r.ReadI32(), r.ReadI32(), r.ReadI32()
	s.Volume, s.Pitch = r.ReadF32(), r.ReadF32()
	if err := r.Err(); err != nil {
		t.Fatalf("sound effect: %v", err)
	}
}

func ConduitSoundID(t *testing.T, name string) int32 {
	t.Helper()
	id, ok := registry.SoundEventID(name)
	if !ok {
		t.Fatalf("no sound event for %s", name)
	}
	return id + 1
}

func (c *Client) ChangeDestroyDirection(x, y, z int32, face int8) {
	c.T.Helper()
	c.Send(protocol.IDPlayPlayerAction, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.PlayerActionChangeDestroyDirection)
		b.PutPosition(x, y, z)
		b.PutI8(face)
		b.PutVarInt(1) // sequence
	})
}
