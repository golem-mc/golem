package servertest

import (
	"maps"
	"strconv"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func (w *WindowedClient) SelectBundle(slot int16, index int32) {
	w.T.Helper()
	w.Send(protocol.IDPlayBundleItemSelected, func(b *protocol.Buffer) {
		b.PutVarInt(int32(slot))
		b.PutVarInt(index)
	})
}

func PlaceChestPair(t *testing.T, w *WindowedClient, item string, x, y, z int32) {
	t.Helper()
	w.FacePlayer(float64(x)+0.5, float64(y), float64(z)+3.5, 0, 0)
	w.SetCreativeSlot(36, ItemStack(t, item, 2))
	w.PlaceBlock(x, y-1, z, protocol.FaceTop)
	w.ExpectBlockAck()
	w.PlaceBlock(x+1, y-1, z, protocol.FaceTop)
	w.ExpectBlockAck()
}

func (w *WindowedClient) AwaitChestSound() (name string, x, y, z float64) {
	w.T.Helper()
	w.AwaitWindowPackets(func(id int32, data []byte) bool {
		if id != protocol.IDPlaySoundEffect {
			return false
		}
		r := protocol.NewReader(data)
		if wire := r.ReadVarInt(); wire > 0 && int(wire) <= len(registry.SoundEvents) {
			name = registry.SoundEvents[wire-1]
		}
		r.ReadVarInt() // Category
		x, y, z = float64(r.ReadI32())/8, float64(r.ReadI32())/8, float64(r.ReadI32())/8
		return true
	})
	return name, x, y, z
}

func (w *WindowedClient) AwaitChestType(x, y, z int32, typ string) {
	w.T.Helper()
	block, ok := registry.BlockByName("minecraft:chest")
	if !ok {
		w.T.Fatalf("the registry has no chest block")
	}
	state, ok := registry.WithProps(block.DefaultState(), registry.PropValue{P: registry.PropFacing, V: "north"}, registry.PropValue{P: registry.PropType, V: typ})
	if !ok {
		w.T.Fatalf("the registry has no north chest of type %q", typ)
	}
	w.AwaitBlockState(x, y, z, state)
}

func ChestWindowOpens(t *testing.T, c *Client) int {
	t.Helper()
	opened := 0
	c.SettleAndCollect(func(id int32, data []byte) {
		if id != protocol.IDPlayOpenScreen {
			return
		}
		r := protocol.NewReader(data)
		r.ReadVarInt() // the window ID
		switch r.ReadVarInt() {
		case protocol.MenuGeneric9x3, protocol.MenuGeneric9x6:
			opened++
		}
	})
	return opened
}

func ShulkerWindowOpens(t *testing.T, c *Client) int {
	t.Helper()
	opened := 0
	c.SettleAndCollect(func(id int32, data []byte) {
		if id != protocol.IDPlayOpenScreen {
			return
		}
		r := protocol.NewReader(data)
		r.ReadVarInt() // the window ID
		if r.ReadVarInt() == protocol.MenuShulkerBox {
			opened++
		}
	})
	return opened
}

func StatePropsOf(t *testing.T, srv *server.Server, x, y, z int32) (string, map[string]string) {
	t.Helper()
	state := srv.BlockAt(x, y, z)
	name, _, ok := registry.BlockStateName(state)
	if !ok {
		t.Fatalf("the block at (%d, %d, %d) is one the registry does not know", x, y, z)
	}
	return name, maps.Clone(registry.StateProps(state))
}

func (w *WindowedClient) Sneak(down bool) {
	w.Send(protocol.IDPlayPlayerInput, func(b *protocol.Buffer) {
		if down {
			b.PutU8(protocol.InputSneak)
		} else {
			b.PutU8(0)
		}
	})
}

func (w *WindowedClient) ExpectSlotCorrection(slot int16, want protocol.ItemStack) {
	w.T.Helper()
	var got *protocol.ItemStack
	w.SettleAndCollect(func(id int32, data []byte) {
		if id != protocol.IDPlayContainerSlot {
			return
		}
		r := protocol.NewReader(data)
		if window := r.ReadVarInt(); window != w.Window {
			return
		}
		r.ReadVarInt() // State ID
		if r.ReadI16() != slot {
			return
		}
		stack, ok := r.ReadSlot()
		if !ok {
			w.T.Errorf("slot %d did not read back", slot)
			return
		}
		got = &stack
	})
	if got == nil {
		w.T.Errorf("slot %d of window %d was not corrected, want %+v", slot, w.Window, want)
	} else if !got.Equal(want) {
		w.T.Errorf("slot %d = %+v, want %+v", slot, *got, want)
	}
}

func (w *WindowedClient) ExpectLidAction(x, y, z int32) (action, param, block int32) {
	w.T.Helper()
	for id, data := range w.Packets(ExpectTimeout) {
		w.T.Helper()
		switch id {
		case protocol.IDPlayBlockAction:
			r := protocol.NewReader(data)
			ax, ay, az := r.ReadPosition()
			if ax != x || ay != y || az != z {
				w.T.Fatalf("block action at (%d, %d, %d), want (%d, %d, %d)", ax, ay, az, x, y, z)
			}
			return int32(r.ReadU8()), int32(r.ReadU8()), r.ReadVarInt()
		}
	}
	w.T.Fatalf("read for a lid action: nothing came within %s", ExpectTimeout)
	return 0, 0, 0
}

func (w *WindowedClient) ExpectContainerSound() (name string, category int32, x, y, z float64, volume, pitch float32) {
	w.T.Helper()
	for id, data := range w.Packets(ExpectTimeout) {
		w.T.Helper()
		switch id {
		case protocol.IDPlaySoundEffect:
			r := protocol.NewReader(data)
			wire := r.ReadVarInt()
			if wire == 0 {
				name = r.ReadString(256)
				r.ReadBool() // fixed range, which an inline event does not use here
			} else {
				if int(wire)-1 < 0 || int(wire)-1 >= len(registry.SoundEvents) {
					w.T.Fatalf("sound effect id %d is not in the registry", wire)
				}
				name = registry.SoundEvents[wire-1]
			}
			category = r.ReadVarInt()
			x = float64(r.ReadI32()) / 8
			y = float64(r.ReadI32()) / 8
			z = float64(r.ReadI32()) / 8
			volume = r.ReadF32()
			pitch = r.ReadF32()
			return name, category, x, y, z, volume, pitch
		}
	}
	w.T.Fatalf("read for a container sound: nothing came within %s", ExpectTimeout)
	return "", 0, 0, 0, 0, 0, 0
}

func (w *WindowedClient) ExpectNoLidAction(srv *server.Server, ticks uint64, x, y, z int32) {
	w.T.Helper()
	AwaitTicks(w.T, srv, ticks)
	w.SettleAndCollect(func(id int32, data []byte) {
		if id != protocol.IDPlayBlockAction {
			return
		}
		r := protocol.NewReader(data)
		ax, ay, az := r.ReadPosition()
		if ax == x && ay == y && az == z {
			w.T.Fatalf("a lid action for (%d, %d, %d) came through the quiet", x, y, z)
		}
	})
}

func ItemID(t *testing.T, name string) int32 {
	t.Helper()
	id, ok := registry.ItemID(name)
	if !ok {
		t.Fatalf("the item registry has no %s", name)
	}
	return id
}

func ItemStack(t *testing.T, name string, count int32) protocol.ItemStack {
	t.Helper()
	return protocol.ItemStack{ItemID: ItemID(t, name), Count: count}
}

type WindowedClient struct {
	*Client
	Window int32
	States map[int32]int32

	WantBlockEntityType int32

	lids    []ChestLid
	drops   []protocol.ItemStack
	lastLid map[[3]int32]int32

	Spills []SpillDrop

	Props map[int32]int32

	pendingDrop int32

	PendingSpill *SpillDrop

	orbs map[int32]bool

	Events []int32
}

type SpillDrop struct {
	Stack      protocol.ItemStack
	X, Y, Z    float64
	Vx, Vy, Vz float64
}

func (w *WindowedClient) Record(id int32, data []byte) bool {
	switch id {
	case protocol.IDPlayBlockAction:
		w.NoteLid(data)
		return true
	case protocol.IDPlayWorldEvent:
		r := protocol.NewReader(data)
		event := r.ReadI32()
		r.ReadPosition()
		w.Events = append(w.Events, event)
		return true
	case protocol.IDPlaySpawnEntity:
		r := protocol.NewReader(data)
		entityID := r.ReadVarInt()
		r.ReadUUID()
		switch r.ReadVarInt() {
		case protocol.EntityTypeItem:
			w.pendingDrop = entityID
			spill := &SpillDrop{}
			spill.X, spill.Y, spill.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
			spill.Vx, spill.Vy, spill.Vz = r.ReadLpVec3()
			w.Spills = append(w.Spills, *spill)
			w.PendingSpill = &w.Spills[len(w.Spills)-1]
		case protocol.EntityTypeExperienceOrb:
			if w.orbs == nil {
				w.orbs = make(map[int32]bool)
			}
			w.orbs[entityID] = true
		}
		return true
	case protocol.IDPlayEntityMetadata:
		r := protocol.NewReader(data)
		entityID := r.ReadVarInt()
		if w.orbs[entityID] {
			return true
		}
		if w.pendingDrop == 0 {
			return false // someone else's state, not a drop's
		}
		if entityID != w.pendingDrop {
			return false
		}
		if index := r.ReadU8(); index != protocol.MetadataIndexItemSlot {
			w.T.Errorf("item metadata index %d, want %d (the Item slot)",
				index, protocol.MetadataIndexItemSlot)
			w.pendingDrop = 0
			return true
		}
		if fieldType := r.ReadVarInt(); fieldType != protocol.MetadataSlot {
			w.T.Errorf("item metadata field type %d, want %d (a slot)",
				fieldType, protocol.MetadataSlot)
			w.pendingDrop = 0
			return true
		}
		if stack, ok := r.ReadSlot(); ok {
			w.drops = append(w.drops, stack)
			if w.PendingSpill != nil {
				w.PendingSpill.Stack = stack
				w.PendingSpill = nil
			}
		} else {
			w.T.Error("a dropped item's stack did not read back")
		}
		w.pendingDrop = 0
		return true
	case protocol.IDPlayContainerProperty:
		r := protocol.NewReader(data)
		if window := r.ReadVarInt(); window != w.Window {
			w.T.Errorf("property for window %d, want the one open (%d)", window, w.Window)
			return true
		}
		if w.Props == nil {
			w.Props = make(map[int32]int32)
		}
		w.Props[int32(r.ReadI16())] = int32(r.ReadI16())
		return true
	}
	return false
}

type ChestLid struct {
	x, y, z int32
	viewers int32
	block   int32
}

var windowNoise = Background.Or(BlockChanges).With(
	protocol.IDPlayAckBlockChange, protocol.IDPlayContainerContent,
	protocol.IDPlayContainerProperty, protocol.IDPlayContainerSlot,
	protocol.IDPlayEntityEquipment, protocol.IDPlayEntityMetadata, protocol.IDPlayEntityPosition,
	protocol.IDPlayEntityPositionRot, protocol.IDPlayEntityRotation,
	protocol.IDPlayLevelParticles, protocol.IDPlayPingResponse, protocol.IDPlayPlayerInfoUpdate,
	protocol.IDPlayRemoveEntities, protocol.IDPlaySetCursorItem, protocol.IDPlaySetEntityMotion,
	protocol.IDPlaySoundEffect, protocol.IDPlaySwingAnimation, protocol.IDPlaySystemChat,
	protocol.IDPlayTeleportEntity, protocol.IDPlayWorldEvent)

func (w *WindowedClient) AwaitWindowPackets(fn func(id int32, data []byte) bool) {
	w.T.Helper()
	for id, data := range w.Packets(ExpectTimeout) {
		w.T.Helper()
		if fn(id, data) {
			return
		}
		if w.Record(id, data) {
			continue
		}
		if !windowNoise.Has(id) {
			w.T.Fatalf("unexpected packet 0x%02X while waiting for a window packet", id)
		}
	}
	w.T.Fatalf("await a window packet: nothing came within %s", ExpectTimeout)
}

func (w *WindowedClient) NoteLid(data []byte) {
	r := protocol.NewReader(data)
	x, y, z := r.ReadPosition()
	if action := r.ReadU8(); action != protocol.ChestActionLid {
		w.T.Errorf("block action %d at (%d,%d,%d), want a chest's lid (1)",
			action, x, y, z)
		return
	}
	viewers := int32(r.ReadU8())
	block := r.ReadVarInt()
	if err := r.Err(); err != nil {
		w.T.Errorf("chest lid action: %v", err)
		return
	}
	w.lids = append(w.lids, ChestLid{x: x, y: y, z: z, viewers: viewers, block: block})
}

func (w *WindowedClient) ExpectLid(x, y, z, viewers int32) {
	w.ExpectLidOf(x, y, z, viewers, protocol.BlockChest)
}

func (w *WindowedClient) ExpectLidOf(x, y, z, viewers, block int32) {
	w.T.Helper()
	for {
		repeated := false
		for i, lid := range w.lids {
			if lid.x != x || lid.y != y || lid.z != z {
				continue
			}
			w.lids = append(w.lids[:i], w.lids[i+1:]...)
			pos := [3]int32{x, y, z}
			if last, ok := w.lastLid[pos]; ok && lid.viewers == last && lid.viewers != viewers {
				repeated = true
				break
			}
			if w.lastLid == nil {
				w.lastLid = make(map[[3]int32]int32)
			}
			w.lastLid[pos] = lid.viewers
			if lid.viewers != viewers {
				w.T.Errorf("the chest at (%d,%d,%d) was told %d viewers, want %d",
					x, y, z, lid.viewers, viewers)
			}
			if lid.block != block {
				w.T.Errorf("the lid action at (%d,%d,%d) named block %d, want %d",
					x, y, z, lid.block, block)
			}
			return
		}
		if repeated {
			continue // the re-send is gone; look again
		}
		w.AwaitWindowPackets(func(id int32, data []byte) bool {
			if id != protocol.IDPlayBlockAction {
				return false
			}
			w.NoteLid(data)
			return true
		})
	}
}

func (w *WindowedClient) AwaitWindowSlot(slot int16, stack protocol.ItemStack) {
	w.T.Helper()
	w.AwaitWindowPackets(func(id int32, data []byte) bool {
		if id != protocol.IDPlayContainerSlot {
			return false
		}
		r := protocol.NewReader(data)
		if got := r.ReadVarInt(); got != w.Window {
			w.T.Errorf("slot correction for window %d, want %d", got, w.Window)
			return true
		}
		w.TrackState(w.Window, r.ReadVarInt())
		gotSlot := r.ReadI16()
		if gotSlot != slot {
			return false
		}
		got, ok := r.ReadSlot()
		if !ok {
			w.T.Errorf("slot %d did not read back", slot)
			return true
		}
		if !got.Equal(stack) {
			w.T.Errorf("slot %d = %+v, want %+v", slot, got, stack)
		}
		return true
	})
}

func (w *WindowedClient) AwaitWindowProperty(property, value int32) {
	w.T.Helper()
	w.AwaitWindowPackets(func(id int32, data []byte) bool {
		if id != protocol.IDPlayContainerProperty {
			return false
		}
		r := protocol.NewReader(data)
		if got := r.ReadVarInt(); got != w.Window {
			w.T.Errorf("property for window %d, want %d", got, w.Window)
			return true
		}
		gotProperty, gotValue := r.ReadI16(), r.ReadI16()
		if int32(gotProperty) != property {
			return false
		}
		if int32(gotValue) != value {
			w.T.Errorf("property %d = %d, want %d", property, gotValue, value)
		}
		return true
	})
}

func (w *WindowedClient) AwaitCursorItem(stack protocol.ItemStack) {
	w.T.Helper()
	w.AwaitWindowPackets(func(id int32, data []byte) bool {
		if id != protocol.IDPlaySetCursorItem {
			return false
		}
		got, ok := protocol.NewReader(data).ReadSlot()
		if !ok {
			w.T.Error("the cursor item did not read back")
			return true
		}
		if !got.Equal(stack) {
			w.T.Errorf("cursor = %+v, want %+v", got, stack)
		}
		return true
	})
}

func (w *WindowedClient) ExpectDrop(stack protocol.ItemStack) {
	w.T.Helper()
	for len(w.drops) == 0 {
		w.AwaitWindowPackets(func(int32, []byte) bool {
			return len(w.drops) > 0
		})
	}
	got := w.drops[0]
	w.drops = w.drops[1:]
	if !got.Equal(stack) {
		w.T.Errorf("dropped %+v, want %+v", got, stack)
	}
}

func (w *WindowedClient) TakeDrop() protocol.ItemStack {
	w.T.Helper()
	for len(w.drops) == 0 {
		w.AwaitWindowPackets(func(int32, []byte) bool {
			return len(w.drops) > 0
		})
	}
	got := w.drops[0]
	w.drops = w.drops[1:]
	return got
}

func (c *Client) Drain() {
	c.T.Helper()
	c.SettleAndCollect(func(int32, []byte) {})
}

func (c *Client) DrainWithin(d time.Duration) {
	c.T.Helper()
	c.SettleAndCollectWithin(d, func(int32, []byte) {})
}

func OpenWindowed(t *testing.T, cfg *config.Config) (*server.Server, *WindowedClient) {
	t.Helper()
	srv, c := Dial(t, cfg)
	return srv, WindowedOf(t, "Testificate", c)
}

func (w *WindowedClient) ExpectContainerOpenType(menu int32, beType int32, x, y, z int32) []protocol.ItemStack {
	w.WantBlockEntityType = beType
	defer func() { w.WantBlockEntityType = -1 }()
	return w.ExpectContainerOpen(menu, true, x, y, z)
}

func WindowedOf(t *testing.T, name string, c *Client) *WindowedClient {
	t.Helper()
	c.Join(name)

	w := &WindowedClient{Client: c, WantBlockEntityType: -1}
	w.Window = 0
	w.States = map[int32]int32{0: 1}
	c.Settle()
	return w
}

func (w *WindowedClient) StateOf(window int32) int32 { return w.States[window] }

func (w *WindowedClient) TrackState(window, state int32) {
	if w.States == nil {
		w.States = map[int32]int32{}
	}
	w.States[window] = state
}

func (w *WindowedClient) Click(slot int16, button int8, mode int32) {
	w.T.Helper()
	w.Send(protocol.IDPlayClickContainer, func(b *protocol.Buffer) {
		b.PutVarInt(w.Window)
		b.PutVarInt(w.StateOf(w.Window))
		b.PutI16(slot)
		b.PutI8(button)
		b.PutVarInt(mode)
		b.PutVarInt(0)   // no changed slots; the server decides
		b.PutBool(false) // nothing carried, as far as the client claims
	})
}

func (w *WindowedClient) CloseWindow() {
	w.T.Helper()
	w.Send(protocol.IDPlayCloseContainerIn, func(b *protocol.Buffer) {
		b.PutVarInt(w.Window)
	})
}

func (w *WindowedClient) ExpectClickResult(slots map[int16]protocol.ItemStack, carried protocol.ItemStack) {
	w.T.Helper()
	w.ExpectClickResultTap(slots, carried, nil)
}

func (w *WindowedClient) ExpectClickResultTap(slots map[int16]protocol.ItemStack, carried protocol.ItemStack, tap func(id int32, data []byte)) {
	w.T.Helper()

	var gotCarried *protocol.ItemStack
	corrected := make(map[int16]protocol.ItemStack)
	record := func(id int32, data []byte) {
		if tap != nil {
			tap(id, data)
		}
		switch id {
		case protocol.IDPlayContainerSlot:
			r := protocol.NewReader(data)
			if window := r.ReadVarInt(); window != w.Window {
				w.T.Errorf("slot correction for window %d, want the one open (%d)", window, w.Window)
				return
			}
			state := r.ReadVarInt()
			slot := r.ReadI16()
			stack, ok := r.ReadSlot()
			if !ok {
				w.T.Errorf("slot %d did not read back", slot)
				return
			}
			w.TrackState(w.Window, state)
			corrected[slot] = stack
		case protocol.IDPlaySetCursorItem:
			stack, ok := protocol.NewReader(data).ReadSlot()
			if !ok {
				w.T.Fatal("the cursor item did not read back")
			}
			gotCarried = &stack
		default:
			w.Record(id, data)
		}
	}
	w.SettleAndCollect(record)

	for slot, want := range slots {
		if got, ok := corrected[slot]; !ok {
			w.T.Errorf("slot %d was not corrected; corrected were %v", slot, corrected)
		} else if !got.Equal(want) {
			w.T.Errorf("slot %d = %+v, want %+v", slot, got, want)
		}
	}
	if gotCarried == nil {
		w.T.Error("the cursor was never told")
	} else if !gotCarried.Equal(carried) {
		w.T.Errorf("cursor = %+v, want %+v", *gotCarried, carried)
	}
}

func (c *Client) UseBlock(x, y, z int32) {
	c.T.Helper()
	c.Send(protocol.IDPlayUseItemOn, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.HandMain)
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

func (w *WindowedClient) ExpectWindowZero() []protocol.ItemStack {
	w.T.Helper()
	w.Window = 0
	var data []byte
	var kept []PushedPacket
	w.SettleAndCollect(func(id int32, payload []byte) {
		if id == protocol.IDPlayContainerContent {
			data = payload
			return
		}
		kept = append(kept, PushedPacket{Id: id, Data: payload})
	})
	w.Unread(kept...)
	if data == nil {
		return nil
	}
	r := protocol.NewReader(data)
	if got := r.ReadVarInt(); got != 0 {
		w.T.Errorf("content window = %d, want the player's own (0)", got)
	}
	w.TrackState(0, r.ReadVarInt())
	slots := make([]protocol.ItemStack, 0, r.ReadVarInt())
	for cap(slots) > len(slots) {
		stack, ok := r.ReadSlot()
		if !ok {
			w.T.Fatalf("slot %d did not read back", len(slots))
		}
		slots = append(slots, stack)
	}
	if err := r.Err(); err != nil {
		w.T.Fatalf("set container content: %v", err)
	}
	return slots
}

var openingNoise = Background.Or(EntityMoves).Or(BlockChanges).With(
	protocol.IDPlayAckBlockChange, protocol.IDPlayEntityEquipment, protocol.IDPlayEntityMetadata,
	protocol.IDPlayPlayerInfoUpdate, protocol.IDPlaySoundEffect, protocol.IDPlaySpawnEntity,
	protocol.IDPlaySwingAnimation, protocol.IDPlaySystemChat, protocol.IDPlayWorldEvent)

func (w *WindowedClient) ExpectContainerOpen(menu int32, _ bool, _, _, _ int32) []protocol.ItemStack {
	w.T.Helper()
	for id, data := range w.Packets(ExpectTimeout) {
		w.T.Helper()
		if w.Record(id, data) {
			continue
		}
		if openingNoise.Has(id) {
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
			if window <= 0 {
				w.T.Errorf("open screen window = %d, want one of the server's own", window)
			}
			if err := r.Err(); err != nil {
				w.T.Fatalf("open screen: %v", err)
			}
			w.Window = window
			return w.ExpectWindowContent()
		default:
			w.T.Fatalf("unexpected packet 0x%02X while the window was opening", id)
		}
	}
	w.T.Fatalf("read the open's packets: nothing came within %s", ExpectTimeout)
	return nil
}

func (w *WindowedClient) ExpectWindowContent() []protocol.ItemStack {
	w.T.Helper()
	var data []byte
	w.AwaitWindowPackets(func(id int32, d []byte) bool {
		if id != protocol.IDPlayContainerContent {
			return false
		}
		data = d
		return true
	})
	r := protocol.NewReader(data)
	if got := r.ReadVarInt(); got != w.Window {
		w.T.Errorf("content window = %d, want %d", got, w.Window)
	}
	w.TrackState(w.Window, r.ReadVarInt())
	slots := make([]protocol.ItemStack, 0, r.ReadVarInt())
	for cap(slots) > len(slots) {
		stack, ok := r.ReadSlot()
		if !ok {
			w.T.Fatalf("slot %d did not read back", len(slots))
		}
		slots = append(slots, stack)
	}
	if err := r.Err(); err != nil {
		w.T.Fatalf("set container content: %v", err)
	}
	return slots
}

func (w *WindowedClient) OpenAnvil(srv *server.Server) []protocol.ItemStack {
	w.T.Helper()
	srv.GiveSlot("Testificate", player.HotbarSlot, ItemStack(w.T, "minecraft:anvil", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	w.Drain()
	w.UseBlock(4, 64, 0)
	return w.ExpectContainerOpen(protocol.MenuAnvil, false, 4, 64, 0)
}

func (w *WindowedClient) RenameInAnvil(name string, result protocol.ItemStack, cost int32) {
	w.T.Helper()
	wantCost := cost != w.Props[server.AnvilCostProperty]
	w.Send(protocol.IDPlayRenameItemIn, func(b *protocol.Buffer) {
		b.PutString(name)
	})
	var gotResult, gotCost bool
	w.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayContainerSlot:
			r := protocol.NewReader(data)
			if got := r.ReadVarInt(); got != w.Window {
				w.T.Errorf("slot correction for window %d, want %d", got, w.Window)
				return
			}
			w.TrackState(w.Window, r.ReadVarInt())
			slot := r.ReadI16()
			if stack, ok := r.ReadSlot(); ok && slot == 2 && stack.Equal(result) {
				gotResult = true
			}
		case protocol.IDPlayContainerProperty:
			r := protocol.NewReader(data)
			if got := r.ReadVarInt(); got != w.Window {
				w.T.Errorf("property for window %d, want %d", got, w.Window)
				return
			}
			if prop, value := r.ReadI16(), r.ReadI16(); int32(prop) == server.AnvilCostProperty {
				if w.Props == nil {
					w.Props = make(map[int32]int32)
				}
				w.Props[server.AnvilCostProperty] = int32(value)
				gotCost = true
				if int32(value) != cost {
					w.T.Errorf("the rename's cost = %d, want %d", value, cost)
				}
			}
		}
	})
	if !gotResult {
		w.T.Error("the rename did not correct the result slot with the renamed stack")
	}
	if wantCost && !gotCost {
		w.T.Error("the rename did not name its cost on the property")
	}
}

func (w *WindowedClient) OpenHopper() {
	w.T.Helper()
	w.SetCreativeSlot(36, ItemStack(w.T, "minecraft:hopper", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	w.UseBlock(4, 64, 0)
	if slots := w.ExpectContainerOpenType(protocol.MenuHopper, protocol.BlockEntityHopper, 4, 64, 0); len(slots) != 5+36 {
		w.T.Errorf("the hopper window has %d slots, want its 5 and the player's 36", len(slots))
	}
}

func AwaitSoundPitch(t *testing.T, c *Client, want string) float32 {
	t.Helper()
	for id, data := range c.Packets(ExpectTimeout) {
		if id != protocol.IDPlaySoundEffect {
			continue
		}
		r := protocol.NewReader(data)
		wire := r.ReadVarInt()
		name := ""
		if wire > 0 && int(wire) <= len(registry.SoundEvents) {
			name = registry.SoundEvents[wire-1]
		}
		r.ReadVarInt() // Category
		r.ReadI32()    // X, in eighths of a block
		r.ReadI32()
		r.ReadI32()
		r.ReadF32() // Volume
		pitch := r.ReadF32()
		if r.Err() != nil {
			t.Fatalf("the %s sound did not read back: %v", want, r.Err())
		}
		if name == want {
			return pitch
		}
	}
	t.Fatalf("no %s sound within %s", want, ExpectTimeout)
	return 0
}

type ContainerSlotPacket struct {
	Window int32
	State  int32
	Slot   int16
	Stack  protocol.ItemStack
}

func (w *WindowedClient) CollectContainerSlots() []ContainerSlotPacket {
	w.T.Helper()
	var got []ContainerSlotPacket
	w.SettleAndCollect(func(id int32, data []byte) {
		if id != protocol.IDPlayContainerSlot {
			return
		}
		r := protocol.NewReader(data)
		p := ContainerSlotPacket{Window: r.ReadVarInt(), State: r.ReadVarInt(), Slot: r.ReadI16()}
		p.Stack, _ = r.ReadSlot()
		w.TrackState(p.Window, p.State)
		got = append(got, p)
	})
	return got
}

type ContentPacket struct {
	Window  int32
	state   int32
	Slots   []protocol.ItemStack
	Carried protocol.ItemStack
}

type ClickResponse struct {
	Slots    map[int16]protocol.ItemStack
	Contents []ContentPacket
	Carried  *protocol.ItemStack
}

func (w *WindowedClient) CollectClickResponse() ClickResponse {
	w.T.Helper()
	got := ClickResponse{Slots: map[int16]protocol.ItemStack{}}
	w.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayContainerSlot:
			r := protocol.NewReader(data)
			window := r.ReadVarInt()
			if window != w.Window {
				w.T.Errorf("slot correction for window %d, want the one open (%d)", window, w.Window)
				return
			}
			w.TrackState(window, r.ReadVarInt())
			slot := r.ReadI16()
			stack, ok := r.ReadSlot()
			if !ok {
				w.T.Errorf("slot %d did not read back", slot)
				return
			}
			got.Slots[slot] = stack
		case protocol.IDPlayContainerContent:
			r := protocol.NewReader(data)
			p := ContentPacket{Window: r.ReadVarInt(), state: r.ReadVarInt()}
			w.TrackState(p.Window, p.state)
			count := r.ReadVarInt()
			for range count {
				stack, ok := r.ReadSlot()
				if !ok {
					w.T.Errorf("content slot %d did not read back", len(p.Slots))
					return
				}
				p.Slots = append(p.Slots, stack)
			}
			carried, ok := r.ReadSlot()
			if !ok {
				w.T.Error("the content's carried stack did not read back")
				return
			}
			p.Carried = carried
			got.Contents = append(got.Contents, p)
		case protocol.IDPlaySetCursorItem:
			stack, ok := protocol.NewReader(data).ReadSlot()
			if !ok {
				w.T.Fatal("the cursor item did not read back")
			}
			got.Carried = &stack
		default:
			w.Record(id, data)
		}
	})
	return got
}

type WindowWirePacket struct {
	Content bool
	Number  int32
	Value   int32
}

func (w *WindowedClient) CollectWindowWire() []WindowWirePacket {
	w.T.Helper()
	var got []WindowWirePacket
	w.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayContainerProperty:
			r := protocol.NewReader(data)
			if window := r.ReadVarInt(); window != w.Window {
				w.T.Errorf("property for window %d, want the one open (%d)", window, w.Window)
				return
			}
			got = append(got, WindowWirePacket{Number: int32(r.ReadI16()), Value: int32(r.ReadI16())})
		case protocol.IDPlayContainerContent:
			r := protocol.NewReader(data)
			window := r.ReadVarInt()
			if window != w.Window {
				w.T.Errorf("content for window %d, want the one open (%d)", window, w.Window)
				return
			}
			w.TrackState(window, r.ReadVarInt())
			got = append(got, WindowWirePacket{Content: true})
		case protocol.IDPlayContainerSlot:
			r := protocol.NewReader(data)
			window := r.ReadVarInt()
			if window != w.Window {
				w.T.Errorf("slot correction for window %d, want the one open (%d)", window, w.Window)
				return
			}
			w.TrackState(window, r.ReadVarInt())
		default:
			w.Record(id, data)
		}
	})
	return got
}

func (w *WindowedClient) ClickWithState(slot int16, button int8, mode, state int32) {
	w.T.Helper()
	w.Send(protocol.IDPlayClickContainer, func(b *protocol.Buffer) {
		b.PutVarInt(w.Window)
		b.PutVarInt(state)
		b.PutI16(slot)
		b.PutI8(button)
		b.PutVarInt(mode)
		b.PutVarInt(0)   // no changed slots; the server decides
		b.PutBool(false) // nothing carried, as far as the client claims
	})
}

func PotionBottle(t *testing.T, item, potion string) protocol.ItemStack {
	t.Helper()
	var contents protocol.Buffer
	contents.PutBool(true)
	contents.PutVarInt(registry.MustPotion(potion))
	contents.PutBool(false) // no custom colour
	contents.PutVarInt(0)   // no custom effects
	contents.PutBool(false) // no custom name
	return protocol.ItemStack{
		ItemID: ItemID(t, item),
		Count:  1,
		Raw: []protocol.RawComponent{{
			Type: protocol.DataComponentPotionContents,
			Data: contents.Bytes(),
		}},
	}
}

func (w *WindowedClient) AwaitWindowZero() ([]protocol.ItemStack, protocol.ItemStack) {
	w.T.Helper()
	w.Window = 0
	var slots []protocol.ItemStack
	var carried protocol.ItemStack
	w.SettleAndCollect(func(id int32, data []byte) {
		if w.Record(id, data) {
			return
		}
		switch id {
		case protocol.IDPlayContainerContent:
			r := protocol.NewReader(data)
			if window := r.ReadVarInt(); window != 0 {
				w.T.Fatalf("content for window %d, want the player's own", window)
			}
			w.TrackState(0, r.ReadVarInt())
			n := r.ReadVarInt()
			for range n {
				stack, ok := r.ReadSlot()
				if !ok {
					w.T.Fatalf("slot %d did not read back", len(slots))
				}
				slots = append(slots, stack)
			}
			var ok bool
			if carried, ok = r.ReadSlot(); !ok {
				w.T.Fatal("the content's cursor did not read back")
			}
		case protocol.IDPlayContainerSlot:
			r := protocol.NewReader(data)
			if window := r.ReadVarInt(); window != 0 {
				return
			}
			w.TrackState(0, r.ReadVarInt())
			slot := r.ReadI16()
			stack, _ := r.ReadSlot()
			if slots == nil {
				slots = make([]protocol.ItemStack, player.OffHandSlot+1)
			}
			if slot >= 0 && int(slot) < len(slots) {
				slots[slot] = stack
			}
		}
	})
	return slots, carried
}

func (w *WindowedClient) AwaitDrops(n int) {
	w.T.Helper()
	for id, data := range w.Packets(ExpectTimeout) {
		w.Record(id, data)
		if len(w.drops) >= n {
			return
		}
	}
	w.T.Fatalf("%d of %d drops within %s", len(w.drops), n, ExpectTimeout)
}

func (w *WindowedClient) PutInGrid(from int16, cells ...int16) {
	w.T.Helper()
	w.Click(from, 0, protocol.ClickModePickup)
	w.SettleTrackingState()
	for _, cell := range cells {
		w.Click(cell, 1, protocol.ClickModePickup)
		w.SettleTrackingState()
	}
}

func (w *WindowedClient) SettleTrackingState() {
	w.T.Helper()
	w.SettleAndCollect(func(id int32, data []byte) {
		if id == protocol.IDPlayContainerSlot || id == protocol.IDPlayContainerContent {
			r := protocol.NewReader(data)
			if window := r.ReadVarInt(); window == w.Window {
				w.TrackState(window, r.ReadVarInt())
			}
			return
		}
		w.Record(id, data)
	})
}

func Dispensing(t *testing.T) (*server.Server, *WindowedClient) {
	t.Helper()
	srv, w := OpenWindowed(t, BlockTestConfig())

	w.FacePlayer(2.5, 64, 0.5, 180, 0)
	w.SetCreativeSlot(36, ItemStack(t, "minecraft:dispenser", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	if name, props := StatePropsOf(t, srv, 4, 64, 0); name != "minecraft:dispenser" || props["facing"] != "south" {
		t.Fatalf("the dispenser stands as %s %v, want one facing south", name, props)
	}
	srv.StopTick()
	return srv, w
}

func (w *WindowedClient) DrainRecorded() {
	w.SettleAndCollect(func(id int32, data []byte) { w.Record(id, data) })
}

type SpawnSeen struct {
	EntityID   int32
	entityType int32
	X, Y, Z    float64
	Vx, Vy, Vz float64
}

func (w *WindowedClient) ExpectSpawned(want int32) SpawnSeen {
	w.T.Helper()
	data := w.ExpectPlay(protocol.IDPlaySpawnEntity)
	r := protocol.NewReader(data)
	seen := SpawnSeen{EntityID: r.ReadVarInt()}
	r.ReadUUID()
	seen.entityType = r.ReadVarInt()
	seen.X, seen.Y, seen.Z = r.ReadF64(), r.ReadF64(), r.ReadF64()
	seen.Vx, seen.Vy, seen.Vz = r.ReadLpVec3()
	if err := r.Err(); err != nil {
		w.T.Fatalf("reading a dispensed body's spawn: %v", err)
	}
	if seen.entityType != want {
		w.T.Errorf("the dispensed body is entity type %d, want %d", seen.entityType, want)
	}
	return seen
}

func (w *WindowedClient) ExpectMetadataSlot(entityID int32) protocol.ItemStack {
	w.T.Helper()
	data := w.ExpectPlay(protocol.IDPlayEntityMetadata)
	r := protocol.NewReader(data)
	if got := r.ReadVarInt(); got != entityID {
		w.T.Fatalf("metadata for entity %d; want the one just spawned (%d)", got, entityID)
	}
	if index := r.ReadU8(); index != protocol.MetadataIndexItemSlot {
		w.T.Fatalf("the body's metadata field %d, want the item slot", index)
	}
	if fieldType := r.ReadVarInt(); fieldType != protocol.MetadataSlot {
		w.T.Fatalf("the body's item slot type %d, want a slot", fieldType)
	}
	stack, ok := r.ReadSlot()
	if !ok {
		w.T.Fatalf("the body's stack did not read back")
	}
	return stack
}

func CollectWindowProps(w *WindowedClient) map[int32]int32 {
	w.SettleAndCollect(func(id int32, data []byte) { w.Record(id, data) })
	props := make(map[int32]int32, len(w.Props))
	maps.Copy(props, w.Props)
	return props
}

func ForgetWindowProps(w *WindowedClient) {
	w.Props = nil
}

func (w *WindowedClient) ClickButton(button int32) {
	w.T.Helper()
	w.Send(protocol.IDPlayContainerButtonClickIn, func(b *protocol.Buffer) {
		b.PutVarInt(w.Window)
		b.PutVarInt(button)
	})
}

func LoadFurnace(t *testing.T, srv *server.Server, w *WindowedClient, input string, count, coal int32) {
	t.Helper()
	w.SetCreativeSlot(36, ItemStack(t, "minecraft:furnace", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.SettleKeeping()
	srv.TickSurvival()
	w.ExpectBlockAck()
	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpen(protocol.MenuFurnace, true, 4, 64, 0)

	w.SetCreativeSlot(36, ItemStack(t, input, count))
	w.Click(30, 0, protocol.ClickModeQuickMove)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		0:  ItemStack(t, input, count),
		30: protocol.ItemStack{},
	}, protocol.ItemStack{})
	w.SetCreativeSlot(37, ItemStack(t, "minecraft:coal", coal))
	w.Click(31, 0, protocol.ClickModeQuickMove)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		1:  ItemStack(t, "minecraft:coal", coal),
		31: protocol.ItemStack{},
	}, protocol.ItemStack{})

	w.CloseWindow()
	w.ExpectWindowZero()
}

func StopTheLoop(t *testing.T, srv *server.Server) {
	t.Helper()
	srv.StopTick()
}

func OpenWindowedOps(t *testing.T, cfg *config.Config) (*server.Server, *WindowedClient) {
	t.Helper()
	srv, c := Dial(t, cfg, OpsListing(t, "Testificate"))
	return srv, WindowedOf(t, "Testificate", c)
}

func JukeboxCommand(disc string, ticks int64) string {
	return `minecraft:jukebox[has_record=true]{RecordItem:{id:"minecraft:music_disc_` + disc +
		`",count:1},ticks_since_song_started:` + strconv.FormatInt(ticks, 10) + `L}`
}

func (w *WindowedClient) PlaceRecipe(recipe, window int32, makeAll bool) (map[int16]protocol.ItemStack, []byte) {
	w.T.Helper()
	w.Send(protocol.IDPlayPlaceRecipe, func(b *protocol.Buffer) {
		b.PutVarInt(window)
		b.PutVarInt(recipe)
		b.PutBool(makeAll)
	})
	slots := make(map[int16]protocol.ItemStack)
	var ghost []byte
	w.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayContainerSlot:
			r := protocol.NewReader(data)
			if got := r.ReadVarInt(); got != w.Window {
				return
			}
			w.TrackState(w.Window, r.ReadVarInt())
			slot := r.ReadI16()
			if stack, ok := r.ReadSlot(); ok {
				slots[slot] = stack
			}
		case protocol.IDPlayPlaceGhostRecipe:
			ghost = data
		default:
			w.Record(id, data)
		}
	})
	return slots, ghost
}

func (w *WindowedClient) ExpectShapedPlanksGhost(data []byte, window int32) {
	w.T.Helper()
	r := protocol.NewReader(data)
	if got := r.ReadVarInt(); got != window {
		w.T.Errorf("ghost recipe for window %d, want %d", got, window)
	}
	if got := r.ReadVarInt(); got != 1 {
		w.T.Errorf("ghost recipe display type = %d, want 1 (shaped)", got)
	}
	if got := r.ReadVarInt(); got != 2 {
		w.T.Errorf("ghost recipe width = %d, want 2", got)
	}
	if got := r.ReadVarInt(); got != 2 {
		w.T.Errorf("ghost recipe height = %d, want 2", got)
	}
	if got := r.ReadVarInt(); got != 4 {
		w.T.Errorf("ghost recipe holds %d squares, want 4", got)
	}
	for i := range 4 {
		if got := r.ReadVarInt(); got != 6 {
			w.T.Errorf("ghost square %d display type = %d, want 6 (tag)", i, got)
		}
		if got := r.ReadVarInt(); got != 0 {
			w.T.Errorf("ghost square %d HolderSet marker = %d, want 0 (tag name)", i, got)
		}
		if got := r.ReadString(32767); got != "minecraft:planks" {
			w.T.Errorf("ghost square %d asks for %q, want minecraft:planks", i, got)
		}
	}
	if got := r.ReadVarInt(); got != 5 {
		w.T.Errorf("ghost result display type = %d, want 5 (item stack)", got)
	}
	table := ItemID(w.T, "minecraft:crafting_table")
	if got := r.ReadVarInt(); got != table {
		w.T.Errorf("ghost result = item %d, want the crafting table", got)
	}
	if got := r.ReadVarInt(); got != 1 {
		w.T.Errorf("ghost result count = %d, want 1", got)
	}
	r.ReadVarInt() // no added components
	r.ReadVarInt() // none removed either
	if got := r.ReadVarInt(); got != 4 {
		w.T.Errorf("ghost station display type = %d, want 4 (item)", got)
	}
	if got := r.ReadVarInt(); got != table {
		w.T.Errorf("ghost station = item %d, want the crafting table", got)
	}
	if err := r.Err(); err != nil {
		w.T.Fatalf("ghost recipe: %v", err)
	}
	if got := r.Remaining(); got != 0 {
		w.T.Errorf("ghost recipe has %d bytes left over", got)
	}
}

const (
	SmithTemplateSlot = int16(0)
	SmithBaseSlot     = int16(1)
	SmithAdditionSlot = int16(2)
	SmithResultSlot   = int16(3)
	SmithHotbar0      = int16(4 + (player.HotbarSlot - player.MainSlot))
)

func (w *WindowedClient) OpenSmithing(srv *server.Server) []protocol.ItemStack {
	w.T.Helper()
	srv.GiveSlot("Testificate", player.HotbarSlot, ItemStack(w.T, "minecraft:smithing_table", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.Drain()
	w.UseBlock(4, 64, 0)
	return w.ExpectContainerOpen(protocol.MenuSmithing, false, 4, 64, 0)
}

func (w *WindowedClient) GiveAndLay(srv *server.Server, stack protocol.ItemStack, slot int16) {
	w.T.Helper()
	srv.GiveSlot("Testificate", player.HotbarSlot, stack)
	w.Drain()
	w.Click(SmithHotbar0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{SmithHotbar0: {}}, stack)
	w.Click(slot, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{slot: stack}, protocol.ItemStack{})
}

func TickBlockEntitiesByHand(srv *server.Server, n int) {
	for range n {
		srv.TickBlockEntities()
	}
}

func PlaceCopperChestPair(t *testing.T, w *WindowedClient, first, second string, x, y, z int32) {
	t.Helper()
	w.FacePlayer(float64(x)+0.5, float64(y), float64(z)+3.5, 0, 0)
	w.SetCreativeSlot(36, ItemStack(t, first, 1))
	w.PlaceBlock(x, y-1, z, protocol.FaceTop)
	w.ExpectBlockAck()
	w.SetCreativeSlot(36, ItemStack(t, second, 1))
	w.PlaceBlock(x+1, y-1, z, protocol.FaceTop)
	w.ExpectBlockAck()
}

func TippedArrow(t *testing.T, potion string) protocol.ItemStack {
	t.Helper()
	var value protocol.Buffer
	value.PutBool(true)
	value.PutVarInt(registry.MustPotion(potion))
	value.PutBool(false) // no custom colour
	value.PutVarInt(0)   // no custom effects
	value.PutBool(false) // no custom name
	return protocol.ItemStack{
		ItemID: MustItemID(t, "minecraft:tipped_arrow"), Count: 1,
		Raw: []protocol.RawComponent{
			{Type: protocol.DataComponentPotionContents, Data: value.Bytes()},
		},
	}
}

func PlaceHopperOnTheGround(t *testing.T, srv *server.Server, w *WindowedClient, x, y, z int32) {
	t.Helper()
	w.SetCreativeSlot(36, ItemStack(t, "minecraft:hopper", 1))
	w.PlaceBlock(x, y-1, z, protocol.FaceTop)
	w.ExpectBlockAck()
	if name, props := StatePropsOf(t, srv, x, y, z); name != "minecraft:hopper" || props["facing"] != "down" {
		t.Fatalf("the hopper stands as %s %v, want a hopper facing down", name, props)
	}
}
