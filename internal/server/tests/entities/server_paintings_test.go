package entities

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

var paintingWallState = registry.MustState("minecraft:stone", nil)

func expectedPaintings(t *testing.T, fits func(width, height int32) bool) map[int32]bool {
	t.Helper()
	variants, ok := registry.Get("minecraft:painting_variant")
	if !ok {
		t.Fatal("the registry carries no painting variants")
	}
	placeable := map[string]bool{}
	for _, tagged := range registry.Tags {
		if tagged.Registry != "minecraft:painting_variant" {
			continue
		}
		for _, tag := range tagged.Tags {
			if tag.Name != "minecraft:placeable" {
				continue
			}
			for _, name := range tag.Entries {
				placeable[name] = true
			}
		}
	}
	fitting := map[int32]bool{}
	largest := int32(0)
	for _, name := range variants.Entries {
		if !placeable[name] {
			continue
		}
		id := variants.ID(name)
		if id < 0 || int(id) >= len(registry.PaintingVariants) {
			continue
		}
		dims := registry.PaintingVariants[id]
		if !fits(dims.Width, dims.Height) {
			continue
		}
		fitting[id] = true
		if area := dims.Width * dims.Height; area > largest {
			largest = area
		}
	}
	expected := map[int32]bool{}
	for id := range fitting {
		if dims := registry.PaintingVariants[id]; dims.Width*dims.Height == largest {
			expected[id] = true
		}
	}
	if len(expected) == 0 {
		t.Fatal("no painting fits the wall the test built")
	}
	return expected
}

func expectPaintingVariant(t *testing.T, variant int32, expected map[int32]bool) (width, height int32) {
	t.Helper()
	if !expected[variant] {
		t.Errorf("painting variant = %d, want one of the largest that fit", variant)
	}
	dims := registry.PaintingVariants[variant]
	return dims.Width, dims.Height
}

func TestPaintingsHangOnAWallFace(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	actor, watcher, actorEntityID := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 65, 5, 5)

	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: servertest.PaintingItem(t), Count: 1})
	actor.MoveToGround(4.5, 64, 3.5, true)
	actor.Settle()

	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	got := watcher.ExpectPaintingSpawn(t, protocol.FaceNorth, 4, 64, 4)
	if got.Pitch != 0 {
		t.Errorf("painting pitch angle = %v, want 0", got.Pitch)
	}
	const northYaw = 180 // degrees; north's body yaw, setDirection's 2D * 90
	if yaw := int32(math.Round(float64(got.Yaw))); yaw != northYaw {
		t.Errorf("painting yaw angle = %v, want north's %d degrees", got.Yaw, northYaw)
	}
	width, height := expectPaintingVariant(t, got.Variant, expectedPaintings(t, func(w, h int32) bool {
		return w <= 1 && h <= 2
	}))
	if width != 1 || height != 2 {
		t.Fatalf("the painting on the two-tall wall was hung %dx%d, want one of the 1x2s", width, height)
	}
	watcher.ExpectPaintingSound(t, "minecraft:entity.painting.place", 4.5, 65, 4.96875)
	if srv.PaintingCount() != 1 {
		t.Errorf("the server holds %d paintings, want the one that was hung", srv.PaintingCount())
	}

	if seq := actor.ExpectBlockAck(); seq != 1 {
		t.Errorf("painting ack sequence = %d, want 1", seq)
	}
	if echoes := actor.ExpectUseEchoes(4, 64, 5, protocol.FaceNorth); echoes[0] != paintingWallState || echoes[1] != 0 {
		t.Errorf("tail echoes = %v, want the stone and the air", echoes)
	}

	actor.PlaceBlock(4, 65, 5, protocol.FaceTop)
	servertest.HoldTicks(t, srv)
	if servertest.ASpawnOfWithinTicks(watcher, srv, 60, protocol.EntityTypePainting) {
		t.Error("a painting was hung on the flat face")
	}
	if seq := actor.ExpectBlockAck(); seq != 1 {
		t.Errorf("top-face ack sequence = %d, want 1", seq)
	}
	if echoes := actor.ExpectUseEchoes(4, 65, 5, protocol.FaceTop); echoes[0] != paintingWallState || echoes[1] != 0 {
		t.Errorf("top-face echoes = %v, want the stone and the air", echoes)
	}

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(actorEntityID, "Actor")
}

func TestPaintingsPickTheLargestVariantsThatFit(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	actor, watcher, _ := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 68, 3, 6)

	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: servertest.PaintingItem(t), Count: 1})
	actor.MoveToGround(6.5, 64, 5.5, true)
	actor.Settle()

	actor.PlaceBlock(4, 66, 5, protocol.FaceEast)
	got := watcher.ExpectPaintingSpawn(t, protocol.FaceEast, 5, 66, 5)
	width, height := expectPaintingVariant(t, got.Variant, expectedPaintings(t, func(w, h int32) bool {
		return w <= 4 && h <= 4
	}))
	if width != 4 || height != 4 {
		t.Fatalf("the painting on the wide wall was hung %dx%d, want one of the 4x4s", width, height)
	}

	actor.PlaceBlock(4, 66, 5, protocol.FaceEast)
	servertest.HoldTicks(t, srv)
	if servertest.ASpawnOfWithinTicks(watcher, srv, 60, protocol.EntityTypePainting) {
		t.Error("a second painting was hung over the first")
	}
	if seq := actor.ExpectBlockAck(); seq != 1 {
		t.Errorf("second use ack sequence = %d, want 1", seq)
	}
	if srv.PaintingCount() != 1 {
		t.Errorf("the server holds %d paintings, want only the first", srv.PaintingCount())
	}
}

func TestPaintingsUseTheItemsVariantComponent(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	actor, watcher, _ := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 68, 3, 6)

	kebab := servertest.PaintingVariantID(t, "minecraft:kebab")
	if dims := registry.PaintingVariants[kebab]; dims.Width != 1 || dims.Height != 1 {
		t.Fatalf("kebab is %dx%d, want the 1x1 this test relies on", dims.Width, dims.Height)
	}
	actor.SetCreativeSlot(player.HotbarSlot, servertest.PaintingStack(t, kebab))
	actor.MoveToGround(6.5, 64, 5.5, true)
	actor.Settle()

	actor.PlaceBlock(4, 66, 5, protocol.FaceEast)
	got := watcher.ExpectPaintingSpawn(t, protocol.FaceEast, 5, 66, 5)
	if got.Variant != kebab {
		t.Errorf("the hung variant = %d, want the item's kebab (%d)", got.Variant, kebab)
	}
	if srv.PaintingCount() != 1 {
		t.Errorf("the server holds %d paintings, want the one that was hung", srv.PaintingCount())
	}
}

func paintingStackWithData(t *testing.T, variant string) protocol.ItemStack {
	t.Helper()
	return protocol.ItemStack{ItemID: servertest.PaintingItem(t), Count: 1,
		Raw: []protocol.RawComponent{entityDataComponent(t, protocol.EntityTypePainting,
			nbt.Compound{"variant": nbt.String(variant)})}}
}

func TestAPaintingFallsWithItsSupport(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	actor, watcher, _ := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 65, 5, 5)

	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: servertest.PaintingItem(t), Count: 1})
	actor.MoveToGround(4.5, 64, 3.5, true)
	actor.Settle()
	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	got := watcher.ExpectPaintingSpawn(t, protocol.FaceNorth, 4, 64, 4)
	expectPaintingVariant(t, got.Variant, expectedPaintings(t, func(w, h int32) bool {
		return w <= 1 && h <= 2
	}))
	watcher.ExpectPaintingSound(t, "minecraft:entity.painting.place", 4.5, 65, 4.96875)
	actor.ExpectBlockAck()
	actor.ExpectUseEchoes(4, 64, 5, protocol.FaceNorth)

	servertest.HoldTicks(t, srv)
	actor.BreakBlock(4, 65, 5)
	actor.Settle()
	servertest.RunTicks(t, srv, 101)
	watcher.ExpectPaintingRemoval(t, got.EntityID)
	watcher.ExpectPaintingSound(t, "minecraft:entity.painting.break", 4.5, 65, 4.96875)
	if srv.PaintingCount() != 0 {
		t.Errorf("the server holds %d paintings after the wall fell, want none", srv.PaintingCount())
	}

	dropped := watcher.AwaitSpawn(protocol.EntityTypeItem)
	meta := watcher.AwaitMetadataFor(dropped.EntityID)
	item := servertest.MetaOf(meta, protocol.MetadataIndexItemSlot)
	if item == nil || item.Typ != protocol.MetadataSlot {
		t.Fatalf("the drop's metadata carries %+v, want the item slot", meta)
	}
	if got := item.SlotVal; got.ItemID != servertest.PaintingItem(t) || got.Count != 1 {
		t.Errorf("the drop holds %+v, want the painting item", got)
	}
}

func TestAPaintingBreaksByAHit(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	actor, watcher, _ := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 65, 5, 5)

	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: servertest.PaintingItem(t), Count: 1})
	actor.MoveToGround(4.5, 64, 3.5, true)
	actor.Settle()
	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	got := watcher.ExpectPaintingSpawn(t, protocol.FaceNorth, 4, 64, 4)
	watcher.ExpectPaintingSound(t, "minecraft:entity.painting.place", 4.5, 65, 4.96875)
	actor.ExpectBlockAck()
	actor.ExpectUseEchoes(4, 64, 5, protocol.FaceNorth)

	actor.Send(protocol.IDPlayAttackIn, func(b *protocol.Buffer) {
		b.PutVarInt(got.EntityID)
	})
	watcher.ExpectPaintingRemoval(t, got.EntityID)
	watcher.ExpectPaintingSound(t, "minecraft:entity.painting.break", 4.5, 65, 4.96875)
	if srv.PaintingCount() != 0 {
		t.Errorf("the server holds %d paintings after the blow, want none", srv.PaintingCount())
	}
	servertest.HoldTicks(t, srv)
	if servertest.ASpawnOfWithinTicks(watcher, srv, 60, protocol.EntityTypeItem) {
		t.Error("a creative blow laid the painting's item")
	}
}

func TestASurvivalBlowLaysThePaintingItemDown(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.SurvivalTestConfig())
	actor, watcher, actorEntityID := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 65, 5, 5)

	srv.GiveSlot("Actor", player.HotbarSlot, protocol.ItemStack{ItemID: servertest.PaintingItem(t), Count: 1})
	actor.MoveToGround(4.5, 64, 3.5, true)
	actor.Settle()
	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	actor.ExpectBlockAck()
	got := watcher.ExpectPaintingSpawn(t, protocol.FaceNorth, 4, 64, 4)
	expectPaintingVariant(t, got.Variant, expectedPaintings(t, func(w, h int32) bool {
		return w <= 1 && h <= 2
	}))
	watcher.ExpectPaintingSound(t, "minecraft:entity.painting.place", 4.5, 65, 4.96875)
	if held := servertest.EquipEntry(watcher.ExpectEquipment(actorEntityID), 0); !held.Empty() {
		t.Errorf("the held stack after the survival placement = %+v, want it spent", held)
	}

	actor.Send(protocol.IDPlayAttackIn, func(b *protocol.Buffer) {
		b.PutVarInt(got.EntityID)
	})
	watcher.ExpectPaintingRemoval(t, got.EntityID)
	watcher.ExpectPaintingSound(t, "minecraft:entity.painting.break", 4.5, 65, 4.96875)
	dropped := watcher.AwaitSpawn(protocol.EntityTypeItem)
	meta := watcher.AwaitMetadataFor(dropped.EntityID)
	if item := servertest.MetaOf(meta, protocol.MetadataIndexItemSlot); item == nil ||
		item.SlotVal.ItemID != servertest.PaintingItem(t) || item.SlotVal.Count != 1 {
		t.Errorf("the blow's drop holds %+v, want the painting item", item)
	}
	if math.Abs(dropped.Vy-0.2) > 0.01 {
		t.Errorf("the drop's upward velocity = %v, want 0.2", dropped.Vy)
	}
	if math.Abs(dropped.Vx) > 0.11 || math.Abs(dropped.Vz) > 0.11 {
		t.Errorf("the drop's sideways velocity = (%v, %v), want each within ±0.1", dropped.Vx, dropped.Vz)
	}
	if math.Abs(dropped.X-4.5) > 1e-9 || math.Abs(dropped.Z-(4.96875-0.15)) > 1e-9 {
		t.Errorf("the drop at (%v, %v), want (4.5, %v): the centre nudged 0.15 north",
			dropped.X, dropped.Z, 4.96875-0.15)
	}
	if math.Abs(dropped.Y-65) > 1e-9 {
		t.Errorf("the drop's feet at y %v, want the painting's centre 65", dropped.Y)
	}
}

func TestAPaintingSurvivesARestart(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()

	srv, connect := servertest.Start(t, cfg)
	actor, watcher, actorEntityID := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 65, 5, 5)

	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: servertest.PaintingItem(t), Count: 1})
	actor.MoveToGround(4.5, 64, 3.5, true)
	actor.Settle()
	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	hung := watcher.ExpectPaintingSpawn(t, protocol.FaceNorth, 4, 64, 4)
	expectPaintingVariant(t, hung.Variant, expectedPaintings(t, func(w, h int32) bool {
		return w <= 1 && h <= 2
	}))
	watcher.ExpectPaintingSound(t, "minecraft:entity.painting.place", 4.5, 65, 4.96875)
	actor.ExpectBlockAck()
	actor.ExpectUseEchoes(4, 64, 5, protocol.FaceNorth)

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(actorEntityID, "Actor")
	srv.FlushMobs()
	srv.Shutdown()

	servertest.EntityFileIs(t, cfg.LevelName, world.ChunkPos{X: 0, Z: 0}, "minecraft:painting", func(compound nbt.Compound) {
		identity, ok := nbt.Get[nbt.IntArray](compound, "UUID")
		if !ok || len(identity) != 4 {
			t.Fatal("the saved painting has no four-word UUID")
		}
		want := servertest.UuidWords(hung.Identity)
		for i := range want {
			if identity[i] != want[i] {
				t.Errorf("saved UUID = %v, want %v (the hung painting's)", identity, want)
				break
			}
		}
		if facing, ok := nbt.Get[nbt.Byte](compound, "facing"); !ok || facing != 2 {
			t.Errorf("facing = %v, %v; want 2 (north's 2D data value)", facing, ok)
		}
		pos, ok := nbt.Get[nbt.IntArray](compound, "block_pos")
		if !ok || len(pos) != 3 || pos[0] != 4 || pos[1] != 64 || pos[2] != 4 {
			t.Errorf("block_pos = %v, %v; want the hanging cell (4, 64, 4)", pos, ok)
		}
		name, ok := nbt.Get[nbt.String](compound, "variant")
		if !ok {
			t.Fatal("the saved painting has no variant")
		}
		variants, _ := registry.Get("minecraft:painting_variant")
		if got := variants.ID(string(name)); got != hung.Variant {
			t.Errorf("saved variant = %q (%d), want the one that was hung (%d)",
				string(name), got, hung.Variant)
		}
	})

	restarted := *cfg
	againSrv, reconnect := servertest.Start(t, &restarted)
	again := reconnect()
	again.Login("Keeper")
	again.Configure()
	shown := again.JoinCapturing("Keeper", map[int32]string{
		protocol.EntityTypePainting: "painting",
	})
	back := servertest.CapturedOr(t, again, shown, "painting", protocol.EntityTypePainting)
	servertest.ExpectUUID(t, back.Uuid, hung.Identity, "painting")
	expectPaintingVariant(t, hungVariant(t, back), expectedPaintings(t, func(w, h int32) bool {
		return w <= 1 && h <= 2
	}))
	if back.X != 4 || back.Y != 64 || back.Z != 4 {
		t.Errorf("the restored painting hangs at (%v, %v, %v), want the cell corner (4, 64, 4)",
			back.X, back.Y, back.Z)
	}
	if got := directionOfPaintingMetadata(t, back); got != protocol.FaceNorth {
		t.Errorf("the restored painting faces %d, want north", got)
	}
	if againSrv.PaintingCount() != 1 {
		t.Errorf("the restarted server holds %d paintings, want the one that was saved", againSrv.PaintingCount())
	}
}

func hungVariant(t *testing.T, e servertest.CapturedEntity) int32 {
	t.Helper()
	field := servertest.MetaOf(e.Meta, protocol.MetadataIndexPaintingVariant)
	if field == nil || field.VarintVal <= 0 {
		t.Fatal("the restored painting's metadata carries no variant")
	}
	return field.VarintVal - 1
}

func directionOfPaintingMetadata(t *testing.T, e servertest.CapturedEntity) int32 {
	t.Helper()
	field := servertest.MetaOf(e.Meta, protocol.MetadataIndexHangingDirection)
	if field == nil {
		t.Fatal("the restored painting's metadata carries no direction")
	}
	return field.VarintVal
}

func TestAnExplosionBreaksAPainting(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	actor, _, _ := servertest.PaintingWatchers(t, connect)
	obsidian := registry.MustState("minecraft:obsidian", nil)
	srv.SetBlock(4, 64, 5, obsidian)
	srv.SetBlock(4, 65, 5, obsidian)

	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: servertest.PaintingItem(t), Count: 1})
	actor.MoveToGround(4.5, 64, 3.5, true)
	actor.Settle()
	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	actor.ExpectBlockAck()
	actor.ExpectUseEchoes(4, 64, 5, protocol.FaceNorth)
	if n := srv.PaintingCount(); n != 1 {
		t.Fatalf("the server holds %d paintings, want the hung one", n)
	}

	if id := srv.SpawnTNT(4.5, 64, 1.5, 1); id == 0 {
		t.Fatal("the TNT never stood up")
	}
	servertest.WaitForTicks(t, srv, 20, func() bool { return srv.PaintingCount() == 0 })
	if srv.BlockAt(4, 64, 5) != obsidian {
		t.Fatal("the blast destroyed the wall, so the painting's fall proves nothing")
	}
}

func editPaintingEntity(t *testing.T, level string, pos world.ChunkPos, edit func(nbt.Compound)) {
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
			if id, _ := nbt.Get[nbt.String](compound, "id"); string(id) != "minecraft:painting" {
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
