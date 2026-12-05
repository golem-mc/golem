package entities

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func diamondStack(t *testing.T, count int32) protocol.ItemStack {
	return servertest.ItemStack(t, "minecraft:diamond", count)
}

func frameRotation(t *testing.T, c *servertest.Client, entityID int32) int32 {
	t.Helper()
	return servertest.FrameMetadataField(t, c, entityID, protocol.MetadataIndexFrameRotation).VarintVal
}

func TestItemFramesHangOnAnyFace(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	actor, watcher, actorEntityID := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 65, 5, 5)
	if !srv.SetBlock(6, 66, 5, servertest.PaintingWallState) {
		t.Fatal("the overhang's chunk is not loaded")
	}

	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: servertest.FrameItemID(t, "minecraft:item_frame"), Count: 1})
	actor.MoveToGround(4.5, 64, 3.5, true)
	actor.Settle()

	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	watcher.ExpectFrameSpawn(t, protocol.EntityTypeItemFrame, servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ, 180, 0, protocol.FaceNorth)
	watcher.ExpectPaintingSound(t, "minecraft:entity.item_frame.place", servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ)
	if n := srv.FrameCount(); n != 1 {
		t.Fatalf("the server holds %d frames, want the hung one", n)
	}
	if seq := actor.ExpectBlockAck(); seq != 1 {
		t.Errorf("frame ack sequence = %d, want 1", seq)
	}
	if echoes := actor.ExpectUseEchoes(4, 64, 5, protocol.FaceNorth); echoes[0] != servertest.PaintingWallState || echoes[1] != 0 {
		t.Errorf("wall echoes = %v, want the stone and the air", echoes)
	}

	actor.PlaceBlock(4, 65, 5, protocol.FaceTop)
	watcher.ExpectFrameSpawn(t, protocol.EntityTypeItemFrame, 4.5, 66.03125, 5.5, 0, 270, protocol.FaceTop)
	watcher.ExpectPaintingSound(t, "minecraft:entity.item_frame.place", 4.5, 66.03125, 5.5)
	actor.ExpectBlockAck()
	actor.ExpectUseEchoes(4, 65, 5, protocol.FaceTop)
	if n := srv.FrameCount(); n != 2 {
		t.Fatalf("the server holds %d frames, want the floor's too", n)
	}

	actor.MoveToGround(6.5, 64, 3.5, true)
	actor.Settle()
	actor.PlaceBlock(6, 66, 5, protocol.FaceBottom)
	watcher.ExpectFrameSpawn(t, protocol.EntityTypeItemFrame, 6.5, 65.96875, 5.5, 0, 90, protocol.FaceBottom)
	watcher.ExpectPaintingSound(t, "minecraft:entity.item_frame.place", 6.5, 65.96875, 5.5)
	actor.ExpectBlockAck()
	actor.ExpectUseEchoes(6, 66, 5, protocol.FaceBottom)
	if n := srv.FrameCount(); n != 3 {
		t.Errorf("the server holds %d frames, want the ceiling's too", n)
	}

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(actorEntityID, "Actor")
}

func TestASecondFrameOrAPaintingOnTheSameWallIsRefused(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	actor, watcher, _ := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 65, 5, 5)

	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: servertest.FrameItemID(t, "minecraft:item_frame"), Count: 1})
	actor.MoveToGround(4.5, 64, 3.5, true)
	actor.Settle()
	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	watcher.ExpectFrameSpawn(t, protocol.EntityTypeItemFrame, servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ, 180, 0, protocol.FaceNorth)
	watcher.ExpectPaintingSound(t, "minecraft:entity.item_frame.place", servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ)
	actor.ExpectBlockAck()
	actor.ExpectUseEchoes(4, 64, 5, protocol.FaceNorth)

	servertest.HoldTicks(t, srv)
	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	actor.SettleKeeping()
	if servertest.ASpawnOfWithinTicks(watcher, srv, 60, protocol.EntityTypeItemFrame) {
		t.Error("a second frame was hung over the first")
	}
	if seq := actor.ExpectBlockAck(); seq != 1 {
		t.Errorf("second use ack sequence = %d, want 1", seq)
	}
	if n := srv.FrameCount(); n != 1 {
		t.Errorf("the server holds %d frames, want the one", n)
	}

	kebab := servertest.PaintingVariantID(t, "minecraft:kebab")
	if dims := registry.PaintingVariants[kebab]; dims.Width != 1 || dims.Height != 1 {
		t.Fatalf("kebab is %dx%d, want the 1x1 this test relies on", dims.Width, dims.Height)
	}
	actor.SetCreativeSlot(player.HotbarSlot, servertest.PaintingStack(t, kebab))
	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	actor.SettleKeeping()
	if servertest.ASpawnOfWithinTicks(watcher, srv, 60, protocol.EntityTypePainting) {
		t.Error("a painting was hung over the frame")
	}
	actor.ExpectBlockAck()

	actor.PlaceBlock(4, 65, 5, protocol.FaceNorth)
	actor.SettleKeeping()
	servertest.WaitFor(t, srv, 60, func() bool { return srv.PaintingCount() == 1 })
	servertest.RunTicks(t, srv, 2)
	pained := watcher.ExpectPaintingSpawn(t, protocol.FaceNorth, 4, 65, 4)
	if pained.Variant != kebab {
		t.Fatalf("the wall's second block was hung with variant %d, want the preset kebab", pained.Variant)
	}
	actor.ExpectBlockAck()
	actor.ExpectUseEchoes(4, 65, 5, protocol.FaceNorth)

	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: servertest.FrameItemID(t, "minecraft:item_frame"), Count: 1})
	actor.PlaceBlock(4, 65, 5, protocol.FaceNorth)
	actor.SettleKeeping()
	if servertest.ASpawnOfWithinTicks(watcher, srv, 60, protocol.EntityTypeItemFrame) {
		t.Error("a frame was hung over the painting")
	}
	actor.ExpectBlockAck()
	if n := srv.FrameCount(); n != 1 {
		t.Errorf("the server holds %d frames after the refusals, want the one", n)
	}
}

func TestGlowItemFramesHoldAndRotateTheirItem(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	actor, watcher, _ := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 65, 5, 5)

	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: servertest.FrameItemID(t, "minecraft:glow_item_frame"), Count: 1})
	actor.MoveToGround(4.5, 64, 3.5, true)
	actor.Settle()
	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	hung := watcher.ExpectFrameSpawn(t, protocol.EntityTypeGlowItemFrame, servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ, 180, 0, protocol.FaceNorth)
	watcher.ExpectPaintingSound(t, "minecraft:entity.glow_item_frame.place", servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ)
	actor.ExpectBlockAck()
	actor.ExpectUseEchoes(4, 64, 5, protocol.FaceNorth)
	if held := hung.Item; !held.Empty() {
		t.Fatalf("the fresh frame holds %+v, want nothing", held)
	}

	actor.SetCreativeSlot(player.HotbarSlot, diamondStack(t, 10))
	actor.UseOn(hung.EntityID)
	if got := servertest.FrameItemSlot(t, watcher, hung.EntityID); got.ItemID != diamondStack(t, 1).ItemID || got.Count != 1 {
		t.Fatalf("the frame holds %+v after the use, want one diamond", got)
	}
	watcher.ExpectPaintingSound(t, "minecraft:entity.glow_item_frame.add_item", servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ)

	for turn := int32(1); turn <= 8; turn++ {
		actor.UseOn(hung.EntityID)
		if got := frameRotation(t, watcher, hung.EntityID); got != turn%8 {
			t.Fatalf("the frame's rotation = %d after %d uses, want %d", got, turn, turn%8)
		}
		watcher.ExpectPaintingSound(t, "minecraft:entity.glow_item_frame.rotate_item", servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ)
	}

	actor.Attack(hung.EntityID)
	if got := servertest.FrameItemSlot(t, watcher, hung.EntityID); !got.Empty() {
		t.Fatalf("the creative blow left the frame holding %+v, want nothing", got)
	}
	watcher.ExpectPaintingSound(t, "minecraft:entity.glow_item_frame.remove_item", servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ)
	if n := srv.FrameCount(); n != 1 {
		t.Fatalf("the server holds %d frames after the blow, want the emptied one", n)
	}
	actor.Attack(hung.EntityID)
	removed, sound, dropped := false, false, false
	servertest.HoldTicks(t, srv)
	watcher.ReadTicks(srv, 60, func(packetID int32, data []byte) bool {
		switch packetID {
		case protocol.IDPlayRemoveEntities:
			r := protocol.NewReader(data)
			if r.ReadVarInt() == 1 && r.ReadVarInt() == hung.EntityID {
				removed = true
			}
		case protocol.IDPlaySoundEffect:
			r := protocol.NewReader(data)
			if id, ok := registry.SoundEventID("minecraft:entity.glow_item_frame.break"); ok && r.ReadVarInt() == id+1 {
				sound = true
			}
		case protocol.IDPlaySpawnEntity:
			r := protocol.NewReader(data)
			r.ReadVarInt()
			r.ReadUUID()
			if r.ReadVarInt() == protocol.EntityTypeItem {
				dropped = true
			}
		}
		return false
	})
	if !removed {
		t.Error("the second blow left the frame in the world")
	}
	if !sound {
		t.Error("the frame came down without its break sound")
	}
	if dropped {
		t.Error("a creative blow laid something behind the frame")
	}
	if n := srv.FrameCount(); n != 0 {
		t.Errorf("the server holds %d frames after the second blow, want none", n)
	}
}

func TestASurvivalBlowPopsTheItemAndTheNextBreaksTheFrame(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.SurvivalTestConfig())
	actor, watcher, actorEntityID := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 65, 5, 5)

	srv.GiveSlot("Actor", player.HotbarSlot, protocol.ItemStack{ItemID: servertest.FrameItemID(t, "minecraft:item_frame"), Count: 1})
	actor.MoveToGround(4.5, 64, 3.5, true)
	actor.Settle()
	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	actor.ExpectBlockAck()
	hung := watcher.ExpectFrameSpawn(t, protocol.EntityTypeItemFrame, servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ, 180, 0, protocol.FaceNorth)
	watcher.ExpectPaintingSound(t, "minecraft:entity.item_frame.place", servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ)
	actor.ExpectUseEchoes(4, 64, 5, protocol.FaceNorth)
	if held := servertest.EquipEntry(watcher.ExpectEquipment(actorEntityID), 0); !held.Empty() {
		t.Fatalf("the survival placement left the hand holding %+v, want it spent", held)
	}

	srv.GiveSlot("Actor", player.HotbarSlot, diamondStack(t, 2))
	actor.UseOn(hung.EntityID)
	if got := servertest.FrameItemSlot(t, watcher, hung.EntityID); got.ItemID != diamondStack(t, 1).ItemID || got.Count != 1 {
		t.Fatalf("the frame holds %+v after the use, want one diamond", got)
	}
	watcher.ExpectPaintingSound(t, "minecraft:entity.item_frame.add_item", servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ)
	if held := servertest.EquipEntry(watcher.ExpectEquipment(actorEntityID), 0); held.ItemID != diamondStack(t, 1).ItemID || held.Count != 1 {
		t.Fatalf("the hand holds %+v after the use, want the one diamond left of two", held)
	}

	actor.MoveToGround(4.5, 64, 2.5, true)
	actor.Settle()
	actor.Attack(hung.EntityID)
	if got := servertest.FrameItemSlot(t, watcher, hung.EntityID); !got.Empty() {
		t.Fatalf("the blow left the frame holding %+v, want nothing", got)
	}
	watcher.ExpectPaintingSound(t, "minecraft:entity.item_frame.remove_item", servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ)
	if dropped := servertest.ExpectDroppedStack(t, watcher); dropped.ItemID != diamondStack(t, 1).ItemID || dropped.Count != 1 {
		t.Fatalf("the blow dropped %+v, want the frame's diamond", dropped)
	}
	if n := srv.FrameCount(); n != 1 {
		t.Fatalf("the server holds %d frames after the first blow, want the emptied one", n)
	}

	actor.Attack(hung.EntityID)
	watcher.ExpectPaintingRemoval(t, hung.EntityID)
	watcher.ExpectPaintingSound(t, "minecraft:entity.item_frame.break", servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ)
	if dropped := servertest.ExpectDroppedStack(t, watcher); dropped.ItemID != servertest.FrameItemID(t, "minecraft:item_frame") || dropped.Count != 1 {
		t.Fatalf("the broken frame dropped %+v, want the frame item", dropped)
	}
	if n := srv.FrameCount(); n != 0 {
		t.Errorf("the server holds %d frames after the second blow, want none", n)
	}
}

func blinkFrameTestSource(t *testing.T, c *servertest.Client) {
	t.Helper()
	servertest.Setblock(t, c, 4, 65, 2, "minecraft:air")
	c.Settle()
	servertest.Setblock(t, c, 4, 65, 2, "minecraft:redstone_block")
	c.Settle()
}

func TestAComparatorReadsAFrameBehindAConductor(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	servertest.LayComparatorScene(t, c, srv, 5, 64, 0)
	servertest.Setblock(t, c, 4, 64, 0, "minecraft:stone")
	c.Settle()

	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: servertest.FrameItemID(t, "minecraft:item_frame"), Count: 1})
	c.MoveToGround(2.5, 64, 0.5, true)
	c.FacePlayer(4.5, 64, 0.5, -90, 0)
	c.Settle()
	c.PlaceBlock(4, 64, 0, protocol.FaceWest)
	const frameX = 3.96875 // the box centre, off the stone's west face
	hung := c.ExpectFrameSpawn(t, protocol.EntityTypeItemFrame, frameX, 64.5, 0.5, 90, 0, protocol.FaceWest)
	c.ExpectBlockAck()
	servertest.ExpectWirePower(t, srv, 6, 64, 0, "0")

	c.SetCreativeSlot(player.HotbarSlot, diamondStack(t, 2))
	c.UseOn(hung.EntityID)
	if got := servertest.FrameItemSlot(t, c, hung.EntityID); got.ItemID != diamondStack(t, 1).ItemID {
		t.Fatal("the frame's slot stayed empty after the use")
	}
	servertest.ExpectWirePower(t, srv, 6, 64, 0, "1")

	for turn := 1; turn <= 7; turn++ {
		c.UseOn(hung.EntityID)
		if got := frameRotation(t, c, hung.EntityID); got != int32(turn) {
			t.Fatalf("the frame's rotation = %d after %d turns, want %d", got, turn, turn)
		}
		servertest.ExpectWirePower(t, srv, 6, 64, 0, strconv.Itoa(turn+1))
	}
	c.UseOn(hung.EntityID)
	if got := frameRotation(t, c, hung.EntityID); got != 0 {
		t.Fatalf("the frame's rotation = %d after the eighth turn, want the wrapped 0", got)
	}
	servertest.ExpectWirePower(t, srv, 6, 64, 0, "1")

	c.Attack(hung.EntityID)
	if got := servertest.FrameItemSlot(t, c, hung.EntityID); !got.Empty() {
		t.Fatal("the blow left the frame holding the diamond")
	}
	c.ExpectPaintingSound(t, "minecraft:entity.item_frame.remove_item", frameX, 64.5, 0.5)
	servertest.ExpectWirePower(t, srv, 6, 64, 0, "0")
}

func TestAnItemFrameSurvivesARestart(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()

	srv, connect := servertest.Start(t, cfg)
	actor, watcher, actorEntityID := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 65, 5, 5)

	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: servertest.FrameItemID(t, "minecraft:item_frame"), Count: 1})
	actor.MoveToGround(4.5, 64, 3.5, true)
	actor.Settle()
	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	hung := watcher.ExpectFrameSpawn(t, protocol.EntityTypeItemFrame, servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ, 180, 0, protocol.FaceNorth)
	watcher.ExpectPaintingSound(t, "minecraft:entity.item_frame.place", servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ)
	actor.ExpectBlockAck()
	actor.ExpectUseEchoes(4, 64, 5, protocol.FaceNorth)

	actor.SetCreativeSlot(player.HotbarSlot, diamondStack(t, 2))
	actor.UseOn(hung.EntityID)
	if got := servertest.FrameItemSlot(t, watcher, hung.EntityID); got.ItemID != diamondStack(t, 1).ItemID {
		t.Fatal("the frame's slot stayed empty after the use")
	}
	actor.UseOn(hung.EntityID)
	if got := frameRotation(t, watcher, hung.EntityID); got != 1 {
		t.Fatalf("the frame's rotation = %d, want the one turn", got)
	}

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(actorEntityID, "Actor")
	srv.FlushMobs()
	srv.Shutdown()

	servertest.EntityFileIs(t, cfg.LevelName, world.ChunkPos{X: 0, Z: 0}, "minecraft:item_frame", func(compound nbt.Compound) {
		identity, ok := nbt.Get[nbt.IntArray](compound, "UUID")
		if !ok || len(identity) != 4 {
			t.Fatal("the saved frame has no four-word UUID")
		}
		want := servertest.UuidWords(hung.Identity)
		for i := range want {
			if identity[i] != want[i] {
				t.Errorf("saved UUID = %v, want %v (the hung frame's)", identity, want)
				break
			}
		}
		if facing, ok := nbt.Get[nbt.Byte](compound, "Facing"); !ok || facing != 2 {
			t.Errorf("Facing = %v, %v; want 2 (north's 3D data value)", facing, ok)
		}
		pos, ok := nbt.Get[nbt.IntArray](compound, "block_pos")
		if !ok || len(pos) != 3 || pos[0] != 4 || pos[1] != 64 || pos[2] != 4 {
			t.Errorf("block_pos = %v, %v; want the hanging cell (4, 64, 4)", pos, ok)
		}
		item, ok := nbt.Get[nbt.Compound](compound, "Item")
		if !ok {
			t.Fatal("the saved frame has no Item")
		}
		if id, _ := nbt.Get[nbt.String](item, "id"); string(id) != "minecraft:diamond" {
			t.Errorf("Item id = %q, want a diamond", string(id))
		}
		if count, ok := nbt.Get[nbt.Int](item, "count"); !ok || count != 1 {
			t.Errorf("Item count = %v, %v; want 1", count, ok)
		}
		if rotation, ok := nbt.Get[nbt.Byte](compound, "ItemRotation"); !ok || rotation != 1 {
			t.Errorf("ItemRotation = %v, %v; want 1 (one turn)", rotation, ok)
		}
		if v, ok := nbt.Get[nbt.Byte](compound, "Invisible"); ok && v != 0 {
			t.Errorf("Invisible = %v, want unset", v)
		}
		if v, ok := nbt.Get[nbt.Byte](compound, "Fixed"); ok && v != 0 {
			t.Errorf("Fixed = %v, want unset", v)
		}
	})

	restarted := *cfg
	againSrv, reconnect := servertest.Start(t, &restarted)
	again := reconnect()
	again.Login("Keeper")
	again.Configure()
	shown := again.JoinCapturing("Keeper", map[int32]string{
		protocol.EntityTypeItemFrame: "frame",
	})
	back := servertest.CapturedOr(t, again, shown, "frame", protocol.EntityTypeItemFrame)
	servertest.ExpectUUID(t, back.Uuid, hung.Identity, "frame")
	if f := servertest.MetaOf(back.Meta, protocol.MetadataIndexHangingDirection); f == nil || f.VarintVal != protocol.FaceNorth {
		t.Errorf("the restored frame's direction = %v, want north", f)
	}
	if f := servertest.MetaOf(back.Meta, protocol.MetadataIndexFrameItem); f == nil || f.SlotVal.ItemID != diamondStack(t, 1).ItemID || f.SlotVal.Count != 1 {
		t.Errorf("the restored frame's item = %v, want one diamond", f)
	}
	if f := servertest.MetaOf(back.Meta, protocol.MetadataIndexFrameRotation); f == nil || f.VarintVal != 1 {
		t.Errorf("the restored frame's rotation = %v, want 1 (the turned one)", f)
	}
	if n := againSrv.FrameCount(); n != 1 {
		t.Errorf("the restarted server holds %d frames, want the saved one", n)
	}
}

func TestAFixedFrameKeepsHangingWithoutSupport(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()

	srv, connect := servertest.Start(t, cfg)
	actor, watcher, actorEntityID := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 65, 5, 5)

	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: servertest.FrameItemID(t, "minecraft:item_frame"), Count: 1})
	actor.MoveToGround(4.5, 64, 3.5, true)
	actor.Settle()
	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	hung := watcher.ExpectFrameSpawn(t, protocol.EntityTypeItemFrame, servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ, 180, 0, protocol.FaceNorth)
	watcher.ExpectPaintingSound(t, "minecraft:entity.item_frame.place", servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ)
	actor.ExpectBlockAck()
	actor.ExpectUseEchoes(4, 64, 5, protocol.FaceNorth)
	actor.SetCreativeSlot(player.HotbarSlot, diamondStack(t, 2))
	actor.UseOn(hung.EntityID)
	if got := servertest.FrameItemSlot(t, watcher, hung.EntityID); got.ItemID != diamondStack(t, 1).ItemID {
		t.Fatal("the frame's slot stayed empty after the use")
	}

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(actorEntityID, "Actor")
	srv.FlushMobs()
	srv.Shutdown()

	editFrameEntity(t, cfg.LevelName, world.ChunkPos{X: 0, Z: 0}, "minecraft:item_frame", func(compound nbt.Compound) {
		compound["Fixed"] = nbt.Byte(1)
		compound["Invisible"] = nbt.Byte(1)
	})

	restarted := *cfg
	againSrv, reconnect := servertest.Start(t, &restarted)
	again := reconnect()
	again.Login("Keeper")
	again.Configure()
	shown := again.JoinCapturing("Keeper", map[int32]string{
		protocol.EntityTypeItemFrame: "frame",
	})
	back := servertest.CapturedOr(t, again, shown, "frame", protocol.EntityTypeItemFrame)
	servertest.ExpectUUID(t, back.Uuid, hung.Identity, "frame")
	if flags := servertest.MetaOf(back.Meta, protocol.MetadataIndexEntityFlags); flags == nil || flags.ByteVal&protocol.EntityFlagInvisible == 0 {
		t.Errorf("the fixed frame's flags = %v, want the invisible bit set", flags)
	}
	if f := servertest.MetaOf(back.Meta, protocol.MetadataIndexFrameItem); f == nil || f.SlotVal.ItemID == 0 {
		t.Fatalf("the restored frame holds nothing, want the diamond it was saved with")
	}

	again.MoveToGround(3.5, 64, 4.5, true)
	again.Settle()
	again.BreakBlock(4, 64, 5)
	if n := againSrv.FrameCount(); n != 1 {
		t.Fatalf("the fixed frame came down with its wall: %d frames left", n)
	}
	servertest.HoldTicks(t, againSrv)
	servertest.AwaitTicks(t, againSrv, 150)
	if n := againSrv.FrameCount(); n != 1 {
		t.Errorf("the survives poll took the fixed frame down: %d frames left", n)
	}

	again.SetCreativeSlot(player.HotbarSlot, diamondStack(t, 2))
	again.UseOn(back.EntityID)
	again.ExpectNoneWithinTicks(againSrv, 10,
		servertest.PacketIs(protocol.IDPlayEntityMetadata, protocol.IDPlaySoundEffect, protocol.IDPlayRemoveEntities))
	if n := againSrv.FrameCount(); n != 1 {
		t.Fatalf("the uses changed the fixed frame's world: %d frames left", n)
	}

	again.Attack(back.EntityID)
	removed, sound, dropped := false, false, false
	again.ReadTicks(againSrv, 60, func(packetID int32, data []byte) bool {
		switch packetID {
		case protocol.IDPlayRemoveEntities:
			r := protocol.NewReader(data)
			if r.ReadVarInt() == 1 && r.ReadVarInt() == back.EntityID {
				removed = true
			}
		case protocol.IDPlaySoundEffect:
			r := protocol.NewReader(data)
			if id, ok := registry.SoundEventID("minecraft:entity.item_frame.break"); ok && r.ReadVarInt() == id+1 {
				sound = true
			}
		case protocol.IDPlaySpawnEntity:
			r := protocol.NewReader(data)
			r.ReadVarInt()
			r.ReadUUID()
			if r.ReadVarInt() == protocol.EntityTypeItem {
				dropped = true
			}
		}
		return false
	})
	if !removed || !sound {
		t.Errorf("the creative blow took the fixed frame = %v with its sound = %v, want both", removed, sound)
	}
	if dropped {
		t.Error("a creative blow laid something behind the fixed frame")
	}
	if n := againSrv.FrameCount(); n != 0 {
		t.Errorf("the server holds %d frames after the blow, want none", n)
	}
}

func TestAnExplosionBreaksAFrameAndDropsBothItems(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	actor, _, _ := servertest.PaintingWatchers(t, connect)
	obsidian := registry.MustState("minecraft:obsidian", nil)
	if !srv.SetBlock(4, 64, 5, obsidian) || !srv.SetBlock(4, 65, 5, obsidian) {
		t.Fatal("the wall's chunk is not loaded")
	}

	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: servertest.FrameItemID(t, "minecraft:glow_item_frame"), Count: 1})
	actor.MoveToGround(4.5, 64, 3.5, true)
	actor.Settle()
	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	got := actor.ExpectFrameSpawn(t, protocol.EntityTypeGlowItemFrame, servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ, 180, 0, protocol.FaceNorth)
	actor.ExpectPaintingSound(t, "minecraft:entity.glow_item_frame.place", servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ)
	actor.ExpectBlockAck()
	actor.ExpectUseEchoes(4, 64, 5, protocol.FaceNorth)
	actor.SetCreativeSlot(player.HotbarSlot, diamondStack(t, 2))
	actor.UseOn(got.EntityID)
	if got2 := servertest.FrameItemSlot(t, actor, got.EntityID); got2.ItemID != diamondStack(t, 1).ItemID {
		t.Fatal("the frame's slot stayed empty after the use")
	}

	servertest.HoldTicks(t, srv)
	if id := srv.SpawnTNT(4.5, 64, 1.5, 1); id == 0 {
		t.Fatal("the TNT never stood up")
	}
	var drops map[string]bool
	servertest.WaitForTicks(t, srv, 5, func() bool {
		drops = map[string]bool{}
		for _, it := range srv.ItemsInDimension("minecraft:overworld") {
			if it.Item == "minecraft:glow_item_frame" || it.Item == "minecraft:diamond" {
				drops[it.Item] = true
			}
		}
		return drops["minecraft:glow_item_frame"] && drops["minecraft:diamond"]
	})
	if srv.BlockAt(4, 64, 5) != obsidian {
		t.Fatal("the blast destroyed the wall, so the frame's fall proves nothing")
	}
	if n := srv.FrameCount(); n != 0 {
		t.Fatalf("the server holds %d frames after the blast, want none", n)
	}

	if !drops["minecraft:glow_item_frame"] || !drops["minecraft:diamond"] {
		t.Errorf("the blast laid %v, want both the glow frame and the diamond", drops)
	}
}

func TestAnArrowPopsAFrameItemThenBreaksTheFrame(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	actor, watcher, _ := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 65, 5, 5)

	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: servertest.FrameItemID(t, "minecraft:item_frame"), Count: 1})
	actor.MoveToGround(4.5, 64, 3.5, true)
	actor.Settle()
	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	hung := watcher.ExpectFrameSpawn(t, protocol.EntityTypeItemFrame, servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ, 180, 0, protocol.FaceNorth)
	watcher.ExpectPaintingSound(t, "minecraft:entity.item_frame.place", servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ)
	actor.ExpectBlockAck()
	actor.ExpectUseEchoes(4, 64, 5, protocol.FaceNorth)
	actor.SetCreativeSlot(player.HotbarSlot, diamondStack(t, 2))
	actor.UseOn(hung.EntityID)
	if got := servertest.FrameItemSlot(t, watcher, hung.EntityID); got.ItemID != diamondStack(t, 1).ItemID {
		t.Fatal("the frame's slot stayed empty after the use")
	}

	actor.MoveToGround(2.5, 64, 3.5, true)
	actor.Settle()

	if id := srv.ShootArrow(4.5, 64.5, 1.5, 0, 0, 10); id == 0 {
		t.Fatal("the arrow never flew")
	}
	if got := servertest.FrameItemSlot(t, watcher, hung.EntityID); !got.Empty() {
		t.Fatalf("the shot left the frame holding %+v, want nothing", got)
	}
	if dropped := servertest.ExpectDroppedStack(t, watcher); dropped.ItemID != diamondStack(t, 1).ItemID {
		t.Fatalf("the shot dropped %+v, want the frame's diamond", dropped)
	}
	if n := srv.FrameCount(); n != 1 {
		t.Fatalf("the server holds %d frames after the first shot, want the emptied one", n)
	}

	servertest.HoldTicks(t, srv)
	if id := srv.ShootArrow(4.5, 64.5, 1.5, 0, 0, 10); id == 0 {
		t.Fatal("the arrow never flew")
	}
	removed, sound := false, false
	var laid protocol.ItemStack
	dropID, haveDrop := int32(0), false
	watcher.ReadTicks(srv, 60, func(packetID int32, data []byte) bool {
		switch packetID {
		case protocol.IDPlayRemoveEntities:
			r := protocol.NewReader(data)
			for i, n := int32(0), r.ReadVarInt(); i < n; i++ {
				if r.ReadVarInt() == hung.EntityID {
					removed = true
				}
			}
		case protocol.IDPlaySoundEffect:
			r := protocol.NewReader(data)
			if id, ok := registry.SoundEventID("minecraft:entity.item_frame.break"); ok && r.ReadVarInt() == id+1 {
				sound = true
			}
		case protocol.IDPlaySpawnEntity:
			r := protocol.NewReader(data)
			eid := r.ReadVarInt()
			r.ReadUUID()
			if r.ReadVarInt() == protocol.EntityTypeItem {
				dropID, haveDrop = eid, true
			}
		case protocol.IDPlayEntityMetadata:
			if !haveDrop {
				return false
			}
			r := protocol.NewReader(data)
			if r.ReadVarInt() != dropID {
				return false
			}
			if fields, ok := servertest.ReadMetadata(r); ok {
				if f := servertest.MetaOf(fields, protocol.MetadataIndexItemSlot); f != nil {
					laid = f.SlotVal
				}
			}
		}
		return false
	})
	if !removed || !sound {
		t.Errorf("the second shot took the frame = %v with its sound = %v, want both", removed, sound)
	}
	if laid.ItemID != servertest.FrameItemID(t, "minecraft:item_frame") || laid.Count != 1 {
		t.Fatalf("the broken frame laid %+v, want the frame item", laid)
	}
	if n := srv.FrameCount(); n != 0 {
		t.Errorf("the server holds %d frames after the second shot, want none", n)
	}
}

func editFrameEntity(t *testing.T, level string, pos world.ChunkPos, id string, edit func(nbt.Compound)) {
	t.Helper()
	servertest.EditChunkRecord(t, servertest.EntityRegionPath(level, pos), pos, func(record []byte) []byte {
		zr, err := zlib.NewReader(bytes.NewReader(record[5:]))
		if err != nil {
			t.Fatalf("decompress the entities: %v", err)
		}
		data, err := io.ReadAll(zr)
		if err != nil {
			t.Fatalf("read the entities: %v", err)
		}
		_, tag, err := nbt.Decode(data)
		if err != nil {
			t.Fatalf("parse the entities: %v", err)
		}
		root, ok := tag.(nbt.Compound)
		if !ok {
			t.Fatalf("entities root is a %s, want a compound", tag.Type())
		}
		entities, _ := nbt.Get[nbt.List](root, "Entities")
		for i, item := range entities.Items {
			compound, ok := item.(nbt.Compound)
			if !ok {
				continue
			}
			if got, _ := nbt.Get[nbt.String](compound, "id"); string(got) != id {
				continue
			}
			edit(compound)
			entities.Items[i] = compound
		}
		encoded, err := nbt.Encode("", root)
		if err != nil {
			t.Fatalf("re-encode the entities: %v", err)
		}
		var compressed bytes.Buffer
		w := zlib.NewWriter(&compressed)
		if _, err := w.Write(encoded); err != nil {
			t.Fatalf("compress the entities: %v", err)
		}
		w.Close()
		out := append([]byte{0, 0, 0, 0, 2}, compressed.Bytes()...)
		binary.BigEndian.PutUint32(out[:4], uint32(len(out)-4))
		return out
	})
}

func placeFrameWithData(t *testing.T, typ int32, data nbt.Compound) (*server.Server, uint8) {
	t.Helper()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	actor, watcher, _ := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 65, 5, 5)
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: servertest.FrameItemID(t, "minecraft:item_frame"),
		Count: 1, Raw: []protocol.RawComponent{entityDataComponent(t, typ, data)}})
	actor.MoveToGround(4.5, 64, 3.5, true)
	actor.Settle()
	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)

	var frameID int32 = -1
	for packetID, payload := range watcher.Packets(servertest.ExpectTimeout) {
		r := protocol.NewReader(payload)
		switch packetID {
		case protocol.IDPlaySpawnEntity:
			id := r.ReadVarInt()
			r.ReadUUID()
			if r.ReadVarInt() == protocol.EntityTypeItemFrame {
				frameID = id
			}
		case protocol.IDPlayEntityMetadata:
			if r.ReadVarInt() != frameID {
				continue
			}
			fields, ok := servertest.ReadMetadata(r)
			if !ok {
				t.Fatal("the frame's metadata carries a field the reader does not know")
			}
			for _, f := range fields {
				if f.Index == 0 {
					return srv, f.ByteVal
				}
			}
			return srv, 0
		}
	}
	t.Fatal("no metadata for the hung frame arrived")
	return srv, 0
}
