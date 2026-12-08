package containers

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestPackSpecialRecipesKeepTheirRecipeIDs(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() {
		slog.SetDefault(prev)
		registry.ApplyPackRecipes(registry.PackRecipes{})
	})
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	servertest.WritePackFile(t, cfg, "p", "minecraft/recipe/decorated_pot.json", `{
		"type":"minecraft:crafting_decorated_pot",
		"back":"minecraft:brick","left":"minecraft:brick","right":"minecraft:brick","front":"minecraft:brick",
		"result":{"id":"minecraft:brick"}}`)
	servertest.WritePackFile(t, cfg, "p", "minecraft/recipe/book_cloning.json", `{
		"type":"minecraft:crafting_special_bookcloning",
		"source":"minecraft:written_book","material":"minecraft:stick",
		"result":{"id":"minecraft:written_book"}}`)
	servertest.WritePackFile(t, cfg, "p", "pk/advancement/repair.json", `{"criteria":{"repaired":{
		"trigger":"minecraft:recipe_crafted","conditions":{"recipe_id":"minecraft:repair_item"}}}}`)

	srv, w := servertest.OpenWindowed(t, cfg)
	if text := logs.String(); strings.Contains(text, "Couldn't parse element recipe") || strings.Contains(text, "built in and not read") {
		t.Fatalf("loading the pack logged a recipe error: %s", text)
	}

	source := writtenForClone(t, 0)
	if id, result := registry.CraftMatch([]protocol.ItemStack{source, servertest.ItemStack(t, "minecraft:book", 1), {}, {}}, 2); id != "" || !result.Empty() {
		t.Errorf("a written book and a book craft %s %+v after book_cloning was overridden to use sticks", id, result)
	}
	clay := make([]protocol.ItemStack, 9)
	for _, i := range []int{1, 3, 5, 7} {
		clay[i] = servertest.ItemStack(t, "minecraft:clay_ball", 1)
	}
	if id, result := registry.CraftMatch(clay, 3); id != "" || !result.Empty() {
		t.Errorf("clay still crafts %s %+v after decorated_pot was overridden to use bricks", id, result)
	}
	bricks := make([]protocol.ItemStack, 9)
	for _, i := range []int{1, 3, 5, 7} {
		bricks[i] = servertest.ItemStack(t, "minecraft:brick", 1)
	}
	if id, result := registry.CraftMatch(bricks, 3); id != "minecraft:decorated_pot" || result.ItemID != servertest.ItemStack(t, "minecraft:brick", 1).ItemID {
		t.Fatalf("bricks craft %s %+v, want decorated_pot -> brick", id, result)
	}

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:crafting_table", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpen(protocol.MenuCrafting, false, 0, 0, 0)

	brick := servertest.ItemStack(t, "minecraft:brick", 4)
	w.SetCreativeSlot(36, brick)
	w.PutInGrid(37, 2, 4, 6, 8)
	var sides [4]protocol.ItemStack
	one := servertest.ItemStack(t, "minecraft:brick", 1)
	for i := range sides {
		sides[i] = one
	}
	wantPot := one
	if !wantPot.SetPotDecorations(sides) {
		t.Fatal("pot decorations refused")
	}
	w.Click(0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{0: {}, 2: {}, 4: {}, 6: {}, 8: {}}, wantPot)
	if t.Failed() {
		return
	}
	w.Click(-999, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{}, protocol.ItemStack{})
	w.ExpectDrop(wantPot)

	w.SetCreativeSlot(36, damagedTool(t, "minecraft:iron_pickaxe", 200))
	w.SetCreativeSlot(37, damagedTool(t, "minecraft:iron_pickaxe", 200))
	w.PutInGrid(37, 1)
	w.PutInGrid(38, 2)
	repaired := damagedTool(t, "minecraft:iron_pickaxe", 138)
	w.Click(0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{0: {}, 1: {}, 2: {}}, repaired)
	if !srv.AdvancementObtained("Testificate", "pk:repair", "repaired") {
		t.Error("repairing two pickaxes did not fire recipe_crafted for minecraft:repair_item")
	}
	w.Click(-999, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{}, protocol.ItemStack{})
	w.ExpectDrop(repaired)

	w.SetCreativeSlot(36, source)
	w.SetCreativeSlot(37, servertest.ItemStack(t, "minecraft:stick", 2))
	w.PutInGrid(37, 1)
	w.PutInGrid(38, 2, 3)
	wantCopy := writtenForClone(t, 1)
	wantCopy.Count = 2
	w.Click(0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{0: {}, 1: source, 2: {}, 3: {}}, wantCopy)
}

func writtenForClone(t *testing.T, generation int32) protocol.ItemStack {
	t.Helper()
	book := servertest.ItemStack(t, "minecraft:written_book", 1)
	if !book.SetWrittenBook(protocol.WrittenBook{
		Title: "Title", Author: "Writer", Generation: generation, Resolved: true,
		Pages: []protocol.WrittenPage{{Raw: protocol.Text{Text: "page"}}},
	}) {
		t.Fatal("SetWrittenBook refused")
	}
	return book
}
