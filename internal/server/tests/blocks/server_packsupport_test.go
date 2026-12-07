package blocks

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestAPackedSoilTagAllowsPlanting(t *testing.T) {
	t.Cleanup(func() { registry.ApplyPackTags(nil) })
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	plants := []struct {
		tag        string
		soil, crop registry.Block
		item       registry.Item
	}{
		{"supports_vegetation", registry.BlockNetheriteBlock, registry.BlockPoppy, registry.ItemPoppy},
		{"supports_crops", registry.BlockStone, registry.BlockWheat, registry.ItemWheatSeeds},
		{"supports_melon_stem", registry.BlockStone, registry.BlockMelonStem, registry.ItemMelonSeeds},
		{"supports_pumpkin_stem", registry.BlockStone, registry.BlockPumpkinStem, registry.ItemPumpkinSeeds},
	}
	writeTag := func(tag, body string) {
		t.Helper()
		servertest.WritePackFile(t, cfg, "soil", "minecraft/tags/block/"+tag+".json", body)
	}
	for _, p := range plants {
		writeTag(p.tag, `{"values":["`+p.soil.Name()+`"]}`)
	}
	srv, c := servertest.Join(t, cfg, "Gardener", servertest.OpsListing(t, "Gardener"))
	servertest.HoldTicks(t, srv)
	for i, p := range plants {
		plant := func(x int32) uint16 {
			t.Helper()
			z := int32(i)
			srv.SetBlock(x, 63, z, p.soil.DefaultState())
			srv.RelightAt(x, z)
			servertest.GiveFarmItem(t, c, p.item.Name())
			c.UseBlock(x, 63, z)
			c.Settle()
			return srv.BlockAt(x, 64, z)
		}
		if got := plant(3); got != p.crop.DefaultState() {
			t.Errorf("%s on tagged %s placed %d, want %s", p.item.Name(), p.soil.Name(), got, p.crop.Name())
		}
		writeTag(p.tag, `{"values":[]}`)
		c.ChatCommand("reload")
		servertest.AwaitCommandFeedback(t, c, "commands.reload.success")
		if got := plant(2); got != 0 {
			t.Errorf("%s on %s after reloading %s placed %d, want air", p.item.Name(), p.soil.Name(), p.tag, got)
		}
	}
}
