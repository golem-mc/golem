package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

// The special crafting recipes whose result depends on the grid's content:
// a banner beside a shield decorates it, and a patterned banner beside a
// blank one of its colour is copied. vanilla: ShieldDecorationRecipe,
// BannerDuplicateRecipe

func patternedBanner(t *testing.T, name string, count int32) protocol.ItemStack {
	t.Helper()
	banner := servertest.ItemStack(t, name, count)
	if !banner.SetBannerPatterns([]protocol.BannerPatternLayer{{Pattern: 3, Dye: 14}, {Pattern: 5, Dye: 2}}) {
		t.Fatal("banner patterns refused")
	}
	return banner
}

func damagedTool(t *testing.T, name string, damage int32) protocol.ItemStack {
	t.Helper()
	stack := servertest.ItemStack(t, name, 1)
	stack.Damage = damage
	return stack
}
func TestSpecialRecipesCraftFromTheGrid(t *testing.T) {
	t.Parallel()
	box := servertest.ItemStack(t, "minecraft:shulker_box", 1)
	box.Container = []protocol.ItemStack{servertest.ItemStack(t, "minecraft:diamond", 3)}
	redBox := box
	redBox.ItemID = servertest.ItemStack(t, "minecraft:red_shulker_box", 1).ItemID
	shield := servertest.ItemStack(t, "minecraft:shield", 1)
	shield.SetBannerPatterns([]protocol.BannerPatternLayer{{Pattern: 3, Dye: 14}, {Pattern: 5, Dye: 2}})
	shield.SetBaseColor(11)
	source := patternedBanner(t, "minecraft:blue_banner", 1)

	tests := []struct {
		name        string
		a, b        protocol.ItemStack
		cell1, want protocol.ItemStack
	}{
		{"banner beside shield", servertest.ItemStack(t, "minecraft:shield", 1), patternedBanner(t, "minecraft:blue_banner", 1), protocol.ItemStack{}, shield},
		{"patterned banner onto blank", source, servertest.ItemStack(t, "minecraft:blue_banner", 1), source, source},
		{"dye on shulker box", box, servertest.ItemStack(t, "minecraft:red_dye", 1), protocol.ItemStack{}, redBox},
		{"dye on leather armour", servertest.ItemStack(t, "minecraft:leather_helmet", 1), servertest.ItemStack(t, "minecraft:red_dye", 1), protocol.ItemStack{}, dyedStack(t, "minecraft:leather_helmet", 0xB02E26)},
		{"two damaged pickaxes", damagedTool(t, "minecraft:iron_pickaxe", 200), damagedTool(t, "minecraft:iron_pickaxe", 200), protocol.ItemStack{}, damagedTool(t, "minecraft:iron_pickaxe", 138)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())
			w.SetCreativeSlot(36, tc.a)
			w.SetCreativeSlot(37, tc.b)
			w.PutInGrid(36, 1)
			w.PutInGrid(37, 2)

			w.Click(0, 0, protocol.ClickModePickup)
			w.ExpectClickResult(map[int16]protocol.ItemStack{0: {}, 1: tc.cell1, 2: {}}, tc.want)
			if got := srv.InventorySlot("Testificate", 1); tc.cell1.Empty() && !got.Empty() {
				t.Errorf("first cell = %+v, want spent", got)
			}
		})
	}
}
