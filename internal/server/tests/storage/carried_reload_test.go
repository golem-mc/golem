package storage

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// A carried block entity loaded from a chunk file keeps what its class reads,
// components and plugin data, and drops a key it never reads and keepPacked.
// vanilla: BlockEntity.loadWithComponents, BannerBlockEntity.loadAdditional
func TestChunkLoadDropsUnreadCarriedKeys(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	// The torch is the one change that writes chunk (0,0) out.
	srv, _ := servertest.Start(t, cfg)
	srv.SetLoadedBlock(5, 64, 5, registry.BlockStates["minecraft:torch"])
	srv.Shutdown()

	path := servertest.ChunkRegionPath(cfg.LevelName, world.ChunkPos{})
	servertest.EditChunkRecord(t, path, world.ChunkPos{}, func(record []byte) []byte {
		zr, err := zlib.NewReader(bytes.NewReader(record[5:]))
		if err != nil {
			t.Fatalf("decompress chunk: %v", err)
		}
		raw, err := io.ReadAll(zr)
		if err != nil {
			t.Fatalf("read chunk: %v", err)
		}
		_, tag, err := nbt.Decode(raw)
		if err != nil {
			t.Fatalf("decode chunk: %v", err)
		}
		root := tag.(nbt.Compound)
		banner := bannerEntity(4)
		banner["lock"] = nbt.Compound{"items": nbt.String("minecraft:stick")}
		banner["CustomName"] = nbt.String("zz")
		banner["keepPacked"] = nbt.Byte(0)
		banner["components"] = nbt.Compound{"minecraft:custom_name": nbt.String("kept")}
		banner["plugins"] = nbt.Compound{"p": nbt.Compound{"n": nbt.Int(1)}}
		root["block_entities"] = nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{banner}}
		out, err := nbt.Encode("", root)
		if err != nil {
			t.Fatalf("encode chunk: %v", err)
		}
		var buf bytes.Buffer
		zw := zlib.NewWriter(&buf)
		zw.Write(out)
		zw.Close()
		newRecord := make([]byte, 5+buf.Len())
		binary.BigEndian.PutUint32(newRecord, uint32(1+buf.Len()))
		newRecord[4] = record[4]
		copy(newRecord[5:], buf.Bytes())
		return newRecord
	})

	restarted := *cfg
	srv, connect := servertest.Start(t, &restarted)
	c := connect()
	c.Login("Reader")
	c.Configure()
	servertest.ChunkAt(t, c, 0, 0)
	tag, ok := srv.BlockEntityTagAt(4, 64, 3)
	if !ok {
		t.Fatal("the banner was not loaded")
	}
	for _, key := range []string{"lock", "keepPacked"} {
		if _, ok := tag[key]; ok {
			t.Errorf("reloaded banner kept %q: %v", key, tag)
		}
	}
	for _, key := range []string{"patterns", "CustomName", "components", "plugins"} {
		if _, ok := tag[key]; !ok {
			t.Errorf("reloaded banner lost %q: %v", key, tag)
		}
	}
}
