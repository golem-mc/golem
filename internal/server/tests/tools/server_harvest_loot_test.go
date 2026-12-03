package tools

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

// vanilla: BeehiveBlock.dropHoneycomb, BlockTransformer.transformBlock,
// PumpkinBlock.useItemOn, SweetBerryBushBlock.useWithoutItem, CaveVines.use
func TestPackOverridesHiveAndRootedDirtHarvests(t *testing.T) {
	// Pack resources are process-wide, so this test must not be parallel.
	t.Cleanup(func() { registry.ApplyPackLoot(nil, nil, nil) })
	cfg := servertest.SurvivalTestConfig()
	cfg.LevelName = t.TempDir()
	for _, harvest := range []struct{ table, block, state, tool string }{
		{"harvest/beehive", "beehive", `,"state":{"honey_level":"5"}`, "shears"},
		{"till/rooted_dirt", "rooted_dirt", "", "iron_hoe"},
		{"carve/pumpkin", "pumpkin", "", "shears"},
		{"harvest/sweet_berry_bush", "sweet_berry_bush", `,"state":{"age":"3"}`, ""},
		{"harvest/cave_vine", "cave_vines", `,"state":{"berries":"true"}`, ""},
	} {
		terms := `{"type":"minecraft:match_block","blocks":"minecraft:` + harvest.block + `"` + harvest.state + `},` +
			`{"type":"minecraft:entity_properties","entity":"interacting_entity","predicate":{"minecraft:entity_type":"minecraft:player"}}`
		if harvest.tool != "" {
			terms += `,{"type":"minecraft:match_tool","predicate":{"items":"minecraft:` + harvest.tool + `"}}`
		}
		servertest.WritePackFile(t, cfg, "harvests", "minecraft/loot_table/"+harvest.table+".json",
			`{"type":"minecraft:block_interact","pools":[{"rolls":1,"condition":{"type":"minecraft:all_of","terms":[`+
				terms+
				`]},"entries":[{"type":"minecraft:item","name":"minecraft:stick"}]}]}`)
	}
	srv, c := servertest.Join(t, cfg, "Gardener")
	servertest.HoldTicks(t, srv)
	srv.GiveSlot("Gardener", player.HotbarSlot, servertest.ItemStack(t, "minecraft:shears", 1))
	srv.SetBlock(3, 64, 0, servertest.BlockStateWith(t, "minecraft:beehive", "facing=north,honey_level=5"))
	c.UseBlock(3, 64, 0)
	c.Settle()
	if got := srv.BlockAt(3, 64, 0); got != registry.BlockBeehive.DefaultState() {
		t.Errorf("sheared hive = %d, want empty hive", got)
	}
	srv.SetBlock(3, 64, -1, registry.BlockPumpkin.DefaultState())
	c.UseBlockSeq(3, 64, -1, protocol.FaceNorth, 1)
	c.Settle()
	if got := registry.BlockOf(srv.BlockAt(3, 64, -1)); got != registry.BlockCarvedPumpkin {
		t.Errorf("carved block = %v, want carved_pumpkin", got)
	}
	srv.GiveSlot("Gardener", player.HotbarSlot, servertest.ItemStack(t, "minecraft:iron_hoe", 1))
	srv.SetBlock(3, 64, 1, registry.BlockRootedDirt.DefaultState())
	c.UseBlockSeq(3, 64, 1, protocol.FaceNorth, 2)
	c.Settle()
	if got := srv.BlockAt(3, 64, 1); got != registry.BlockDirt.DefaultState() {
		t.Errorf("tilled block = %d, want dirt", got)
	}
	srv.GiveSlot("Gardener", player.HotbarSlot, protocol.ItemStack{})
	srv.SetBlock(3, 64, 2, servertest.BlockStateWith(t, "minecraft:sweet_berry_bush", "age=3"))
	c.UseBlockSeq(3, 64, 2, protocol.FaceNorth, 3)
	c.Settle()
	if got := srv.BlockAt(3, 64, 2); got != servertest.BlockStateWith(t, "minecraft:sweet_berry_bush", "age=1") {
		t.Errorf("picked bush = %d, want age=1", got)
	}
	srv.SetBlock(2, 65, 2, registry.BlockStone.DefaultState())
	srv.SetBlock(2, 64, 2, servertest.BlockStateWith(t, "minecraft:cave_vines", "age=0,berries=true"))
	c.UseBlockSeq(2, 64, 2, protocol.FaceNorth, 4)
	c.Settle()
	if got := srv.BlockAt(2, 64, 2); got != servertest.BlockStateWith(t, "minecraft:cave_vines", "age=0,berries=false") {
		t.Errorf("picked cave vine = %d, want berries=false", got)
	}
	items := srv.ItemsInDimension(world.DimensionName)
	if len(items) != 5 {
		t.Fatalf("harvests = %+v, want five stick entities", items)
	}
	for _, item := range items {
		if item.Item != "minecraft:stick" || item.Count != 1 {
			t.Errorf("harvest = %+v, want a stick and no default harvest drop", item)
		}
	}
}
