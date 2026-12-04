package storage

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestChunkLoadDropsUnreadCarriedKeys(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	srv, _ := servertest.Start(t, cfg)
	srv.SetLoadedBlock(4, 64, 3, registry.BlockWhiteBanner.DefaultState())
	srv.SetLoadedBlock(6, 64, 3, registry.BlockSuspiciousSand.DefaultState())
	srv.Shutdown()

	pos := world.ChunkPos{}
	path := servertest.ChunkRegionPath(cfg.LevelName, pos)
	banner := bannerEntity(4)
	banner["lock"] = nbt.Compound{"items": nbt.String("minecraft:stick")}
	banner["CustomName"] = nbt.String("zz")
	banner["keepPacked"] = nbt.Byte(0)
	banner["components"] = nbt.Compound{"minecraft:custom_name": nbt.String("kept")}
	banner["plugins"] = nbt.Compound{"p": nbt.Compound{"n": nbt.Int(1)}}
	servertest.EditChunkRecord(t, path, pos, func([]byte) []byte {
		root := servertest.ReadBlockChunkNBT(t, path, pos)
		root["block_entities"] = nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{banner, brushableEntity(6)}}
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
		if !nbt.Equal(tag[key], banner[key]) {
			t.Errorf("reloaded banner %s = %#v, want %#v", key, tag[key], banner[key])
		}
	}

	srv.SetLoadedBlock(5, 64, 5, registry.BlockStone.DefaultState())
	srv.Shutdown()
	root := servertest.ReadBlockChunkNBT(t, path, pos)
	entities, _ := nbt.Get[nbt.List](root, "block_entities")
	for _, entry := range entities.Items {
		sand, _ := nbt.CompoundView(entry)
		if sand["id"] != nbt.String("minecraft:brushable_block") {
			continue
		}
		if got := sand["LootTable"]; got != nbt.String("minecraft:archaeology/desert_pyramid") {
			t.Errorf("saved brushable LootTable = %#v, want minecraft:archaeology/desert_pyramid", got)
		}
		for _, key := range []string{"hit_direction", "item"} {
			if _, ok := sand[key]; ok {
				t.Errorf("saved brushable block kept %q: %v", key, sand)
			}
		}
		return
	}
	t.Fatal("saved chunk is missing the brushable block")
}
