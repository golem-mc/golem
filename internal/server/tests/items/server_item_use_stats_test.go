package items

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/inventory"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func expectUsed(t *testing.T, srv *server.Server, item string, want int32) {
	t.Helper()
	if got := itemStat(srv, registry.StatUsed, item); got != want {
		t.Errorf("used %s = %d, want %d", item, got, want)
	}
}

func underFeet(srv *server.Server) (x, y, z int32) {
	pos := srv.PlayerPosition("Actor")
	return int32(math.Floor(pos.X)), int32(math.Floor(pos.Y)) - 1, int32(math.Floor(pos.Z))
}

func giveStack(t *testing.T, srv *server.Server, slot int, item string, n int32) {
	t.Helper()
	srv.GiveSlot("Actor", slot, protocol.ItemStack{ItemID: servertest.ItemIDOrDie(t, item), Count: n})
}

func aimedAtWater(t *testing.T, item string) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, actor, _ := servertest.ToolScene(t, item)
	actor.MoveTo(8.5, 64, 0.5, 0, 45)
	actor.Settle()
	x, y, z := underFeet(srv)
	for dx := int32(-2); dx <= 2; dx++ {
		for dz := int32(0); dz <= 4; dz++ {
			srv.SetBlock(x+dx, y, z+dz, registry.MustState("minecraft:water", nil))
		}
	}
	actor.Settle()
	servertest.UseHeld(actor, 0, 45)
	actor.Settle()
	return srv, actor
}

func TestScoopingWithABucketCountsAsUsed(t *testing.T) {
	t.Parallel()
	srv, _ := aimedAtWater(t, "minecraft:bucket")
	expectUsed(t, srv, "minecraft:bucket", 1)
}

func TestAShotBowCountsAsUsed(t *testing.T) {
	t.Parallel()
	srv, actor, _ := servertest.ToolScene(t, "minecraft:bow")
	giveStack(t, srv, player.HotbarSlot+1, "minecraft:arrow", 5)
	actor.Settle()

	servertest.DrawBow(actor, -90, 0)
	actor.Settle()
	for i := 0; srv.BowTicks("Actor") < 15; i++ {
		if i == 40 {
			t.Fatalf("40 ticks drew the bow %d ticks, want 15", srv.BowTicks("Actor"))
		}
		srv.TickSurvival()
	}
	servertest.ReleaseBow(actor)
	actor.Settle()

	expectUsed(t, srv, "minecraft:bow", 1)
}

func TestAnEatenMealCountsAsUsed(t *testing.T) {
	t.Parallel()
	srv, actor, _ := servertest.ToolScene(t, "minecraft:bread")
	srv.SetFood("Actor", 10)
	actor.UseItemRightClicks(protocol.HandMain)
	actor.Settle()
	for range 40 {
		srv.TickSurvival()
	}
	actor.Settle()
	expectUsed(t, srv, "minecraft:bread", 1)
}

func mineStoneWith(t *testing.T, stack protocol.ItemStack) *server.Server {
	t.Helper()
	srv, actor, _ := servertest.ToolScene(t, "minecraft:stone")
	srv.GiveSlot("Actor", player.HotbarSlot, stack)
	srv.SetBlock(3, 64, 0, registry.MustState("minecraft:stone", nil))
	actor.Settle()

	actor.BreakBlock(3, 64, 0)
	actor.Settle()
	for range 200 {
		if srv.BlockAt(3, 64, 0) == registry.MustState("minecraft:air", nil) {
			break
		}
		srv.RunTick()
	}
	actor.Settle()
	if srv.BlockAt(3, 64, 0) != registry.MustState("minecraft:air", nil) {
		t.Fatal("the stone was never broken")
	}
	return srv
}

func TestMiningABlockCountsTheToolAsUsed(t *testing.T) {
	t.Parallel()
	pick := servertest.EnchantedStack(t, "minecraft:netherite_pickaxe", "minecraft:efficiency", 5)
	expectUsed(t, mineStoneWith(t, pick), "minecraft:netherite_pickaxe", 1)
}

func TestKnowledgeBookWithSpecialRecipes(t *testing.T) {
	cfg := servertest.SurvivalTestConfig()
	cfg.LevelName = t.TempDir()
	servertest.WritePackFile(t, cfg, "test", "test/recipe/brew.json",
		`{"type":"minecraft:brewing","input":{"item":"minecraft:potion"},"reagent":{"item":"minecraft:stick"},"output":{"id":"minecraft:diamond"}}`)
	t.Cleanup(func() { registry.ApplyPackRecipes(registry.PackRecipes{}) })
	srv, actor := servertest.Join(t, cfg, "Actor")
	servertest.HoldTicks(t, srv)

	use := func(recipes ...string) {
		t.Helper()
		srv.GiveSlot("Actor", player.HotbarSlot, protocol.ItemStack{
			ItemID: int32(registry.ItemKnowledgeBook), Count: 1, Recipes: recipes,
		})
		actor.UseItemRightClicks(protocol.HandMain)
		actor.Settle()
		if got := srv.InventorySlot("Actor", player.HotbarSlot); !got.Empty() {
			t.Errorf("book with %v still in hand after use", recipes)
		}
	}
	use("minecraft:diamond_axe", "test:missing")
	expectUsed(t, srv, "minecraft:knowledge_book", 0)
	use("minecraft:oak_boat", "minecraft:firework_rocket", "test:brew")
	expectUsed(t, srv, "minecraft:knowledge_book", 1)
	use("minecraft:firework_rocket")
	expectUsed(t, srv, "minecraft:knowledge_book", 2)

	if !srv.SaveAll(true) {
		t.Fatal("save-all failed")
	}
	book := inventory.RecipeBookOf(servertest.ReadPlayerFile(t, servertest.PlayerFile(cfg.LevelName, "Actor")))
	if !book.Knows("minecraft:oak_boat") {
		t.Error("mixed knowledge book did not unlock the oak boat")
	}
	for _, name := range []string{"minecraft:diamond_axe", "minecraft:firework_rocket", "test:brew"} {
		if book.Knows(name) {
			t.Errorf("unexpected recipe %s in the saved book", name)
		}
	}
}
