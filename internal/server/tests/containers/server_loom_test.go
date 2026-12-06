package containers

import (
	"testing"

	"github.com/golem-mc/golem/nbt"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

const (
	loomBannerSlot  = int16(0)
	loomDyeSlot     = int16(1)
	loomPatternSlot = int16(2)
	loomResultSlot  = int16(3)
	loomHotbar0     = int16(4 + (player.HotbarSlot - player.MainSlot))
)

func loomBanner(t *testing.T, layers ...protocol.BannerPatternLayer) protocol.ItemStack {
	t.Helper()
	banner := servertest.ItemStack(t, "minecraft:white_banner", 1)
	if len(layers) > 0 && !banner.SetBannerPatterns(layers) {
		t.Fatal("banner layers refused")
	}
	return banner
}

func openLoom(t *testing.T, w *servertest.WindowedClient) []protocol.ItemStack {
	t.Helper()
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:loom", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	w.UseBlock(4, 64, 0)
	return w.ExpectContainerOpen(protocol.MenuLoom, false, 4, 64, 0)
}

func layInLoom(t *testing.T, w *servertest.WindowedClient, hotbar int16, stack protocol.ItemStack, slot int16) {
	t.Helper()
	w.SetCreativeSlot(36+hotbar, stack)
	w.Click(loomHotbar0+hotbar, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{loomHotbar0 + hotbar: {}}, stack)
	w.Click(slot, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{slot: stack}, protocol.ItemStack{})
}

func TestLoomAppliesTheSelectedPattern(t *testing.T) {
	t.Parallel()
	_, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())
	openLoom(t, w)
	servertest.ForgetWindowProps(w)

	banner := servertest.ItemStack(t, "minecraft:white_banner", 2)
	dye := servertest.ItemStack(t, "minecraft:black_dye", 2)
	layInLoom(t, w, 0, banner, loomBannerSlot)
	layInLoom(t, w, 1, dye, loomDyeSlot)
	servertest.ForgetWindowProps(w)

	first := registry.BannerPatternTagIDs("minecraft:no_item_required")[0]
	want := loomBanner(t, protocol.BannerPatternLayer{Pattern: first, Dye: 15})
	w.ClickButton(0)
	expectCorrectedSlots(w, map[int16]protocol.ItemStack{loomResultSlot: want})
	if got, ok := servertest.CollectWindowProps(w)[server.LoomSelectedProperty]; !ok || got != 0 {
		t.Errorf("the selection property = %d (present %t), want 0", got, ok)
	}

	if layers, ok := want.BannerPatternsOf(); !ok || len(layers) != 1 {
		t.Fatalf("the offered banner's layers = %v, %t, want one", layers, ok)
	}

	servertest.ForgetWindowProps(w)
	w.Click(loomResultSlot, 0, protocol.ClickModePickup)
	expectTableTake(w, "minecraft:ui.loom.take_result", map[int16]protocol.ItemStack{
		loomBannerSlot: servertest.ItemStack(t, "minecraft:white_banner", 1),
		loomDyeSlot:    servertest.ItemStack(t, "minecraft:black_dye", 1),
	}, want)
}

func storedStack(t *testing.T, item string, components nbt.Compound) protocol.ItemStack {
	t.Helper()
	stack, ok := registry.StoredStack(nbt.Compound{
		"id": nbt.String(item), "count": nbt.Int(1), "components": components,
	})
	if !ok {
		t.Fatalf("%s with %v refused", item, components)
	}
	return stack
}

func TestLoomOffersAPatternItemsOwnProvidedPatterns(t *testing.T) {
	t.Parallel()
	_, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())
	openLoom(t, w)
	patterns, ok := registry.Get("minecraft:banner_pattern")
	if !ok {
		t.Fatal("no banner_pattern registry")
	}
	creeper := patterns.ID("minecraft:creeper")
	provided := nbt.Compound{"minecraft:provides_banner_patterns": nbt.List{
		Items: []nbt.Tag{nbt.String("minecraft:flower"), nbt.String("minecraft:creeper")},
	}}

	layInLoom(t, w, 0, servertest.ItemStack(t, "minecraft:white_banner", 1), loomBannerSlot)
	layInLoom(t, w, 1, servertest.ItemStack(t, "minecraft:red_dye", 1), loomDyeSlot)

	paper := storedStack(t, "minecraft:paper", provided)
	w.SetCreativeSlot(36+2, paper)
	w.Click(loomHotbar0+2, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{loomHotbar0 + 2: {}}, paper)
	w.Click(loomPatternSlot, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{}, paper)
	w.Click(loomHotbar0+2, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{loomHotbar0 + 2: paper}, protocol.ItemStack{})

	layInLoom(t, w, 3, storedStack(t, "minecraft:flower_banner_pattern", provided), loomPatternSlot)
	servertest.ForgetWindowProps(w)
	w.ClickButton(1)
	expectCorrectedSlots(w, map[int16]protocol.ItemStack{
		loomResultSlot: loomBanner(t, protocol.BannerPatternLayer{Pattern: creeper, Dye: 14}),
	})
}

func TestLoomResultJoinsADoubleClickCollect(t *testing.T) {
	t.Parallel()
	_, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())
	openLoom(t, w)
	layInLoom(t, w, 0, servertest.ItemStack(t, "minecraft:white_banner", 1), loomBannerSlot)
	layInLoom(t, w, 1, servertest.ItemStack(t, "minecraft:black_dye", 1), loomDyeSlot)
	first := registry.BannerPatternTagIDs("minecraft:no_item_required")[0]
	want := loomBanner(t, protocol.BannerPatternLayer{Pattern: first, Dye: 15})
	w.ClickButton(0)
	expectCorrectedSlots(w, map[int16]protocol.ItemStack{loomResultSlot: want})

	w.SetCreativeSlot(36+2, want)
	w.Click(loomHotbar0+2, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{loomHotbar0 + 2: {}}, want)

	got := want
	got.Count = 2
	w.Click(loomHotbar0+3, 0, protocol.ClickModeCollect)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		loomBannerSlot: {}, loomDyeSlot: {}, loomResultSlot: {},
	}, got)
}

func TestLoomRefusesADyeWithoutADyeComponent(t *testing.T) {
	t.Parallel()
	_, w := servertest.OpenWindowedOps(t, servertest.BlockTestConfig())
	w.ChatCommand("item replace entity @s hotbar.1 with minecraft:white_dye[!minecraft:dye]")
	openLoom(t, w)
	dye := servertest.ItemStack(t, "minecraft:white_dye", 1)
	if !dye.Remove(protocol.DataComponentDye) {
		t.Fatal("dye removal refused")
	}

	w.Click(loomHotbar0+1, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{loomHotbar0 + 1: {}}, dye)
	w.Click(loomDyeSlot, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{}, dye)
	w.Click(loomHotbar0+1, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{loomHotbar0 + 1: dye}, protocol.ItemStack{})

	w.Click(loomHotbar0+1, 0, protocol.ClickModeQuickMove)
	w.ExpectClickResult(map[int16]protocol.ItemStack{loomHotbar0 + 1: {}, 4: dye}, protocol.ItemStack{})
}
