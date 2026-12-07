package blocks

import (
	"encoding/binary"
	"fmt"
	"github.com/golem-mc/golem/internal/server/servertest"
	"os"
	"path/filepath"

	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func lodestoneCompass(t *testing.T, count int32, dimension string, x, y, z int32) protocol.ItemStack {
	t.Helper()
	locked := servertest.ItemStack(t, "minecraft:compass", count)
	locked.SetLodestoneTracker(protocol.LodestoneTracker{
		Target:  &protocol.LodestoneTarget{Dimension: dimension, X: x, Y: y, Z: z},
		Tracked: true,
	})
	return locked
}

func clearedLodestoneCompass(t *testing.T, count int32) protocol.ItemStack {
	t.Helper()
	cleared := servertest.ItemStack(t, "minecraft:compass", count)
	cleared.SetLodestoneTracker(protocol.LodestoneTracker{Tracked: true})
	return cleared
}

func shapeLodestone(t *testing.T, srv *server.Server, x, y, z int32) {
	t.Helper()
	state, ok := registry.FindState("minecraft:lodestone", nil)
	if !ok {
		t.Fatal("the registry has no lodestone")
	}
	srv.SetLoadedBlock(x, y, z, state)
}

type lodestoneClick struct {
	sounds  []servertest.PlaySoundEffect
	updates []servertest.SlotUpdate
}

func clickBlockAndCollect(t *testing.T, c *servertest.Client, x, y, z int32) lodestoneClick {
	t.Helper()
	return clickBlockAndCollectWithHand(t, c, protocol.HandMain, x, y, z)
}

func clickBlockAndCollectWithHand(t *testing.T, c *servertest.Client, hand, x, y, z int32) lodestoneClick {
	t.Helper()
	useBlockWithHand(c, hand, x, y, z)
	var click lodestoneClick
	for packetID, data := range c.Packets(servertest.ExpectTimeout) {
		switch packetID {
		case protocol.IDPlayAckBlockChange:
			return click
		case protocol.IDPlaySoundEffect:
			click.sounds = append(click.sounds, servertest.DecodePlaySoundEffect(t, data))
		case protocol.IDPlayContainerSlot:
			r := protocol.NewReader(data)
			r.ReadVarInt() // the window, the player's own here
			r.ReadVarInt() // the state ID
			click.updates = append(click.updates, servertest.SlotUpdate{
				Slot:  r.ReadI16(),
				Stack: servertest.MustReadSlot(t, r),
			})
		}
	}
	t.Fatalf("the click on (%d, %d, %d) was never acknowledged within %s", x, y, z, servertest.ExpectTimeout)
	return click
}

func useBlockWithHand(c *servertest.Client, hand, x, y, z int32) {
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

func slotUpdateOf(t *testing.T, click lodestoneClick, slot int16) protocol.ItemStack {
	t.Helper()
	for _, update := range click.updates {
		if update.Slot == slot {
			return update.Stack
		}
	}
	t.Fatalf("the click set no slot %d; it set %+v", slot, click.updates)
	return protocol.ItemStack{}
}

func expectLockSound(t *testing.T, click lodestoneClick, x, y, z int32) {
	t.Helper()
	id, ok := registry.SoundEventID("minecraft:item.lodestone_compass.lock")
	if !ok {
		t.Fatal("the sound registry has no lodestone compass lock")
	}
	for _, sound := range click.sounds {
		if sound.RegistryID != id {
			continue
		}
		if sound.Category != protocol.SoundCategoryPlayer {
			t.Errorf("the lock sound's category = %d, want %d (players)", sound.Category, protocol.SoundCategoryPlayer)
		}
		if wx, wy, wz := (x*8)+4, (y*8)+4, (z*8)+4; sound.X != wx || sound.Y != wy || sound.Z != wz {
			t.Errorf("the lock sound at (%d %d %d), want the block's centre (%d %d %d)",
				sound.X, sound.Y, sound.Z, wx, wy, wz)
		}
		if sound.Volume != 1 || sound.Pitch != 1 {
			t.Errorf("the lock sound's volume, pitch = %v, %v, want 1, 1", sound.Volume, sound.Pitch)
		}
		return
	}
	t.Errorf("the click played no lodestone compass lock among %+v", click.sounds)
}

func TestACompassLocksOntoALodestone(t *testing.T) {
	locked := lodestoneCompass(t, 1, "minecraft:overworld", 2, 63, 1)
	plain := servertest.ItemStack(t, "minecraft:compass", 1)
	boundFull := lodestoneCompass(t, 64, "minecraft:overworld", 2, 63, 1)
	boundFull.SetUseRemainder(servertest.ItemStack(t, "minecraft:stick", 1))
	for _, tc := range []struct {
		name string
		give protocol.ItemStack
		want map[int16]protocol.ItemStack
	}{
		{"a stack of one changes in place", plain, map[int16]protocol.ItemStack{int16(player.HotbarSlot): locked}},
		{"a stack of two splits one off", servertest.ItemStack(t, "minecraft:compass", 2), map[int16]protocol.ItemStack{int16(player.HotbarSlot): plain, int16(player.HotbarSlot + 1): locked}},
		{"a full stack already locked merges back without remainder", boundFull, map[int16]protocol.ItemStack{int16(player.HotbarSlot): boundFull}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, connect := servertest.Start(t, servertest.SurvivalTestConfig())
			shapeLodestone(t, srv, 2, 63, 1)

			c := connect().Join("Wanderer")
			srv.GiveSlot("Wanderer", player.HotbarSlot, tc.give)

			click := clickBlockAndCollect(t, c, 2, 63, 1)
			expectLockSound(t, click, 2, 63, 1)
			if len(click.updates) != len(tc.want) {
				t.Fatalf("the click set %d slots (%+v), want %d", len(click.updates), click.updates, len(tc.want))
			}
			for slot, want := range tc.want {
				if got := slotUpdateOf(t, click, slot); !got.Equal(want) {
					t.Errorf("slot %d = %+v, want %+v", slot, got, want)
				}
			}
			c.Disconnect()
		})
	}
}

func TestALodestoneInTheNetherLocksItsDimensionIntoTheCompass(t *testing.T) {
	t.Parallel()
	cfg := servertest.NetherTestConfig(t, servertest.SurvivalTestConfig())
	srv, c := servertest.Join(t, cfg, "Crosser")
	srv.GiveSlot("Crosser", player.HotbarSlot, servertest.ItemStack(t, "minecraft:compass", 1))

	srv.MovePlayerToDimension("Crosser", "minecraft:the_nether", 8.5, 40, 8.5)
	c.MarkLoaded()
	c.ExpectViewWithinTicks(srv, 200)
	state, ok := registry.FindState("minecraft:lodestone", nil)
	if !ok {
		t.Fatal("the registry has no lodestone")
	}
	if !srv.SetBlockInDimension("minecraft:the_nether", 5, 39, 8, state) {
		t.Fatal("the nether at the lodestone was not loaded")
	}

	click := clickBlockAndCollect(t, c, 5, 39, 8)
	expectLockSound(t, click, 5, 39, 8)
	if len(click.updates) != 1 {
		t.Fatalf("the click set %d slots (%+v), want the held one alone", len(click.updates), click.updates)
	}
	want := lodestoneCompass(t, 1, "minecraft:the_nether", 5, 39, 8)
	if got := slotUpdateOf(t, click, int16(player.HotbarSlot)); !got.Equal(want) {
		t.Errorf("slot %d = %+v, want %+v", player.HotbarSlot, got, want)
	}
	c.Disconnect()
}

func TestALodestoneCompassSurvivesASaveAndReload(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalTestConfig()
	srv, connect := servertest.Start(t, cfg)
	shapeLodestone(t, srv, 2, 63, 1)

	c := connect().Join("Keeper")
	srv.GiveSlot("Keeper", player.HotbarSlot, servertest.ItemStack(t, "minecraft:compass", 1))

	click := clickBlockAndCollect(t, c, 2, 63, 1)
	want := lodestoneCompass(t, 1, "minecraft:overworld", 2, 63, 1)
	if got := slotUpdateOf(t, click, int16(player.HotbarSlot)); !got.Equal(want) {
		t.Fatalf("slot %d = %+v, want %+v", player.HotbarSlot, got, want)
	}
	c.Disconnect()
	srv.Shutdown()

	root := servertest.ReadPlayerFile(t, servertest.PlayerFile(cfg.LevelName, "Keeper"))
	items, ok := nbt.Get[nbt.List](root, "Inventory")
	if !ok || len(items.Items) != 1 {
		t.Fatalf("Inventory = %v, %v; want the one stack that holds something", items, ok)
	}
	entry, ok := items.Items[0].(nbt.Compound)
	if !ok {
		t.Fatalf("the stack entry is a %s, want a compound", items.Items[0].Type())
	}
	components, ok := nbt.Get[nbt.Compound](entry, "components")
	if !ok {
		t.Fatal("the stack carries no components")
	}
	tracker, ok := nbt.Get[nbt.Compound](components, "minecraft:lodestone_tracker")
	if !ok {
		t.Fatalf("the components carry no lodestone tracker: %v", components)
	}
	if _, hasTracked := tracker["tracked"]; hasTracked {
		t.Errorf("the tracker = %v, want tracked left out at its default", tracker)
	}
	target, ok := nbt.Get[nbt.Compound](tracker, "target")
	if !ok {
		t.Fatalf("the tracker carries no target: %v", tracker)
	}
	if got, _ := nbt.Get[nbt.String](target, "dimension"); got != "minecraft:overworld" {
		t.Errorf("the target's dimension = %q, want minecraft:overworld", got)
	}
	pos, ok := nbt.Get[nbt.IntArray](target, "pos")
	if !ok || len(pos) != 3 {
		t.Fatalf("the target's pos = %v, %v; want the three ints of the block", pos, ok)
	}
	for i, wantX := range []int32{2, 63, 1} {
		if pos[i] != wantX {
			t.Errorf("pos[%d] = %d, want %d", i, pos[i], wantX)
		}
	}

	restarted := *cfg
	_, reconnect := servertest.Start(t, &restarted)
	again := reconnect()
	again.Login("Keeper")
	again.Configure()
	slots := again.Inventory()
	var found int
	for slot, stack := range slots {
		if stack.Empty() {
			continue
		}
		found++
		if slot != player.HotbarSlot {
			t.Errorf("slot %d holds %+v, want it empty", slot, stack)
			continue
		}
		if !stack.Equal(want) {
			t.Errorf("slot %d = %+v, want %+v", slot, stack, want)
		}
	}
	if found != 1 {
		t.Errorf("%d slots hold something, want the one compass", found)
	}
	again.Disconnect()
}

func TestABrokenLodestoneClearsTheCompassTarget(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.SurvivalTestConfig())
	shapeLodestone(t, srv, 2, 63, 1)

	c := connect().Join("Wanderer")
	srv.GiveSlot("Wanderer", player.HotbarSlot, servertest.ItemStack(t, "minecraft:compass", 1))

	click := clickBlockAndCollect(t, c, 2, 63, 1)
	want := lodestoneCompass(t, 1, "minecraft:overworld", 2, 63, 1)
	if got := slotUpdateOf(t, click, int16(player.HotbarSlot)); !got.Equal(want) {
		t.Fatalf("slot %d = %+v, want %+v", player.HotbarSlot, got, want)
	}

	air, _ := registry.FindState("minecraft:air", nil)
	if !srv.SetBlock(2, 63, 1, air) {
		t.Fatal("the lodestone did not go")
	}
	servertest.AwaitTicks(t, srv, 5)
	cleared := clearedLodestoneCompass(t, 1)
	if got := srv.InventorySlot("Wanderer", player.HotbarSlot); !got.Equal(cleared) {
		t.Errorf("after the break slot %d = %+v, want the target cleared to %+v",
			player.HotbarSlot, got, cleared)
	}
	c.Disconnect()
}

func TestLodestoneCompassUnloadedTarget(t *testing.T) {
	t.Parallel()
	const dim = "minecraft:overworld"
	const never, withLodestone, without, unreadable, pastEnd = 98765, 200000, 300000, 400000, 500000
	cfg := servertest.SurvivalTestConfig()
	cfg.LevelName = t.TempDir()
	rx, rz := int32(unreadable>>4)>>5, int32(unreadable>>4)>>5
	region := filepath.Join(world.DimensionDir(cfg.LevelName, world.DimensionName), "region", fmt.Sprintf("r.%d.%d.mca", rx, rz))
	pastEndChunk := int32(pastEnd >> 4)
	pastEndRegion := filepath.Join(filepath.Dir(region), fmt.Sprintf("r.%d.%d.mca", pastEndChunk>>5, pastEndChunk>>5))
	srv, c := servertest.Join(t, cfg, "Wanderer", func(srv *server.Server) {
		shapeLodestone(t, srv, withLodestone, 64, withLodestone)
		stone, _ := registry.FindState("minecraft:stone", nil)
		srv.SetLoadedBlock(without, 64, without, stone)
		if err := os.MkdirAll(filepath.Dir(region), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(region, []byte{0, 0, 0, 2}, 0o644); err != nil { // a truncated header
			t.Fatal(err)
		}
		header := make([]byte, 8192)
		index := (pastEndChunk & 31) * 33 // x and z share the slot's low bits
		binary.BigEndian.PutUint32(header[index*4:], 0xFFFF<<8|1)
		if err := os.WriteFile(pastEndRegion, header, 0o644); err != nil {
			t.Fatal(err)
		}
	})
	servertest.HoldTicks(t, srv)
	slots := []struct {
		slot int
		at   int32
		y    int32
		kept bool
	}{
		{player.HotbarSlot, never, 64, false},
		{player.HotbarSlot + 1, withLodestone, 64, true},
		{player.HotbarSlot + 2, without, 64, false},
		{player.HotbarSlot + 3, unreadable, 64, true},
		{player.HotbarSlot + 4, pastEnd, 64, true},
		{1, never, 64, true}, // a crafting input
	}
	for _, s := range slots {
		srv.GiveSlot("Wanderer", s.slot, lodestoneCompass(t, 1, dim, s.at, s.y, s.at))
	}
	cleared := map[int16]bool{}
	c.ReadTicks(srv, 1, func(id int32, data []byte) bool {
		if id != protocol.IDPlayContainerSlot {
			return false
		}
		r := protocol.NewReader(data)
		r.ReadVarInt() // the window
		r.ReadVarInt() // the state ID
		slot := r.ReadI16()
		if servertest.MustReadSlot(t, r).Equal(clearedLodestoneCompass(t, 1)) {
			cleared[slot] = true
		}
		return false
	})
	for _, s := range slots {
		if cleared[int16(s.slot)] == s.kept {
			t.Errorf("target %d: slot %d cleared on the client = %v after one tick, want %v",
				s.at, s.slot, cleared[int16(s.slot)], !s.kept)
		}
		want := clearedLodestoneCompass(t, 1)
		if s.kept {
			want = lodestoneCompass(t, 1, dim, s.at, s.y, s.at)
		}
		if got := srv.InventorySlot("Wanderer", s.slot); !got.Equal(want) {
			t.Errorf("target %d: slot %d = %+v, want %+v", s.at, s.slot, got, want)
		}
		if srv.ChunkLoadedInDimension(dim, s.at, s.at) {
			t.Errorf("target %d: the check loaded its chunk", s.at)
		}
	}
	if st, err := os.Stat(region); err != nil || st.Size() != 4 {
		t.Errorf("truncated region file after the tick: %v, %v; want it left at 4 bytes", st, err)
	}
	c.Disconnect()
}

func TestOnlyCompassTicksLodestoneTracker(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Wanderer")
	servertest.HoldTicks(t, srv)
	tracker := protocol.LodestoneTracker{
		Target:  &protocol.LodestoneTarget{Dimension: "minecraft:overworld", X: 2, Y: 64, Z: 1},
		Tracked: true,
	}
	stick := servertest.ItemStack(t, "minecraft:stick", 1)
	stick.SetLodestoneTracker(tracker)
	compass := servertest.ItemStack(t, "minecraft:compass", 1)
	compass.SetLodestoneTracker(tracker)
	srv.GiveSlot("Wanderer", player.HotbarSlot, stick)
	srv.GiveSlot("Wanderer", player.HotbarSlot+1, compass)

	servertest.RunTicks(t, srv, 1)
	if got := srv.InventorySlot("Wanderer", player.HotbarSlot); !got.Equal(stick) {
		t.Errorf("stick = %+v, want it unchanged %+v", got, stick)
	}
	cleared := clearedLodestoneCompass(t, 1)
	if got := srv.InventorySlot("Wanderer", player.HotbarSlot+1); !got.Equal(cleared) {
		t.Errorf("compass = %+v, want %+v", got, cleared)
	}
	c.Disconnect()
}
