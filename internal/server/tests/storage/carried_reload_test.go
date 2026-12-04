package storage

import (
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
	servertest.EditChunkRecord(t, path, world.ChunkPos{}, func([]byte) []byte {
		root := servertest.ReadBlockChunkNBT(t, path, world.ChunkPos{})
		banner := bannerEntity(4)
		banner["lock"] = nbt.Compound{"items": nbt.String("minecraft:stick")}
		banner["CustomName"] = nbt.String("zz")
		banner["keepPacked"] = nbt.Byte(0)
		banner["components"] = nbt.Compound{"minecraft:custom_name": nbt.String("kept")}
		banner["plugins"] = nbt.Compound{"p": nbt.Compound{"n": nbt.Int(1)}}
		sand := nbt.Compound{
			"id": nbt.String("minecraft:brushable_block"), "x": nbt.Int(6), "y": nbt.Int(64), "z": nbt.Int(3),
			"LootTable":     nbt.String("archaeology/desert_pyramid"),
			"item":          nbt.Compound{"id": nbt.String("minecraft:diamond"), "count": nbt.Int(1)},
			"hit_direction": nbt.Long(4294967298),
		}
		root["block_entities"] = nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{banner, sand}}
		return servertest.ZlibChunkRecord(t, root)
	})

	restarted := *cfg
	srv, _ = servertest.Start(t, &restarted)
	servertest.HoldTicks(t, srv)
	if out := srv.RunRconLine("forceload add 0 0"); len(out) != 1 || out[0].Translate != "commands.forceload.added.single" {
		t.Fatalf("forceload: %+v", out)
	}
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
	sandTag, ok := srv.BlockEntityTagAt(6, 64, 3)
	if !ok {
		t.Fatal("the brushable block was not loaded")
	}
	if _, ok := sandTag["hit_direction"]; ok {
		t.Errorf("reloaded brushable block saves hit_direction: %v", sandTag)
	}
	if _, ok := sandTag["item"]; ok {
		t.Errorf("reloaded brushable block kept its item beside a loot table: %v", sandTag)
	}
}
