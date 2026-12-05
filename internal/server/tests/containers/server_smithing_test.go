package containers

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const (
	smithTemplateSlot = int16(0)
	smithBaseSlot     = int16(1)
	smithAdditionSlot = int16(2)
	smithResultSlot   = int16(3)
	smithHotbar0      = int16(4 + (player.HotbarSlot - player.MainSlot))
)

func smithingErrorProp(w *servertest.WindowedClient) (value int32, told bool) {
	w.T.Helper()
	props := servertest.CollectWindowProps(w)
	value, told = props[server.SmithingRecipeErrorProperty]
	return value, told
}

func TestTheSmithingTableUpgradesAnEnchantedPickaxe(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.SurvivalTestConfig())

	if slots := w.OpenSmithing(srv); len(slots) != 40 {
		t.Fatalf("the smithing window has %d slots, want its 4 and the player's 36", len(slots))
	}
	if got, told := smithingErrorProp(w); !told || got != 0 {
		t.Fatalf("the error property opened at %d (told %t), want a stated 0", got, told)
	}
	servertest.ForgetWindowProps(w)

	template := servertest.ItemStack(t, "minecraft:netherite_upgrade_smithing_template", 1)
	w.GiveAndLay(srv, template, smithTemplateSlot)
	pickaxe := servertest.ItemStack(t, "minecraft:diamond_pickaxe", 1)
	pickaxe.Damage = 1561
	pickaxe.Enchantments = map[int32]int32{servertest.SharpnessID(t): 5}
	w.GiveAndLay(srv, pickaxe, smithBaseSlot)
	if _, told := smithingErrorProp(w); told {
		t.Error("an incomplete table was told of a recipe error")
	}

	ingot := servertest.ItemStack(t, "minecraft:netherite_ingot", 1)
	srv.GiveSlot("Testificate", player.HotbarSlot, ingot)
	w.Drain()
	w.Click(smithHotbar0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{smithHotbar0: {}}, ingot)
	w.Click(smithAdditionSlot, 0, protocol.ClickModePickup)
	netherite := servertest.ItemStack(t, "minecraft:netherite_pickaxe", 1)
	netherite.Damage = pickaxe.Damage
	netherite.Enchantments = pickaxe.Enchantments
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		smithAdditionSlot: ingot,
		smithResultSlot:   netherite,
	}, protocol.ItemStack{})
	if _, told := smithingErrorProp(w); told {
		t.Error("a table whose recipe takes its inputs was told of an error")
	}

	w.Click(smithResultSlot, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		smithTemplateSlot: {},
		smithBaseSlot:     {},
		smithAdditionSlot: {},
		smithResultSlot:   {},
	}, netherite)
	if !slices.Contains(w.Events, protocol.WorldEventSmithingUse) {
		t.Errorf("no smithing use event played; the events were %v", w.Events)
	}
}

func TestTheSmithingTableKeepsTheBasesRemovedDefaults(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalTestConfig()
	cfg.LevelName = t.TempDir()
	srv, w := servertest.OpenWindowed(t, cfg)
	w.OpenSmithing(srv)
	servertest.ForgetWindowProps(w)

	template := servertest.ItemStack(t, "minecraft:netherite_upgrade_smithing_template", 1)
	w.GiveAndLay(srv, template, smithTemplateSlot)
	pickaxe := servertest.ItemStack(t, "minecraft:diamond_pickaxe", 1)
	if !pickaxe.Remove(protocol.DataComponentMaxDamage) {
		t.Fatal("max_damage is not a removable component")
	}
	w.GiveAndLay(srv, pickaxe, smithBaseSlot)
	ingot := servertest.ItemStack(t, "minecraft:netherite_ingot", 1)
	srv.GiveSlot("Testificate", player.HotbarSlot, ingot)
	w.Drain()
	w.Click(smithHotbar0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{smithHotbar0: {}}, ingot)
	w.Click(smithAdditionSlot, 0, protocol.ClickModePickup)
	netherite := servertest.ItemStack(t, "minecraft:netherite_pickaxe", 1)
	netherite.Remove(protocol.DataComponentMaxDamage)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		smithAdditionSlot: ingot,
		smithResultSlot:   netherite,
	}, protocol.ItemStack{})

	w.Click(smithResultSlot, 0, protocol.ClickModePickup)
	w.Drain()
	w.Click(smithHotbar0, 0, protocol.ClickModePickup)
	w.Drain()
	w.Disconnect()
	root := servertest.ReadPlayerFile(t, servertest.PlayerFile(cfg.LevelName, "Testificate"))
	items, _ := nbt.Get[nbt.List](root, "Inventory")
	found := false
	for _, item := range items.Items {
		entry := item.(nbt.Compound)
		if id, _ := nbt.Get[nbt.String](entry, "id"); id != "minecraft:netherite_pickaxe" {
			continue
		}
		found = true
		components, _ := nbt.Get[nbt.Compound](entry, "components")
		if _, ok := components["!minecraft:max_damage"]; !ok {
			t.Errorf("saved netherite pickaxe components = %v, want !minecraft:max_damage", components)
		}
	}
	if !found {
		t.Errorf("no netherite pickaxe in the saved inventory %v", items)
	}
}

func trimPatternOf(t *testing.T, template string) int32 {
	t.Helper()
	for _, recipe := range registry.SmithingTrimRecipes {
		if name, ok := registry.ItemName(recipe.Template[0]); ok && name == template {
			return recipe.Pattern
		}
	}
	t.Fatalf("the generated trim recipes have none for %s", template)
	return -1
}

func TestTheSmithingTableTrimsArmour(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.SurvivalTestConfig())

	w.OpenSmithing(srv)
	servertest.ForgetWindowProps(w)

	template := servertest.ItemStack(t, "minecraft:sentry_armor_trim_smithing_template", 1)
	w.GiveAndLay(srv, template, smithTemplateSlot)
	helmet := servertest.ItemStack(t, "minecraft:diamond_helmet", 1)
	w.GiveAndLay(srv, helmet, smithBaseSlot)
	ingot := servertest.ItemStack(t, "minecraft:iron_ingot", 1)
	srv.GiveSlot("Testificate", player.HotbarSlot, ingot)
	w.Drain()
	w.Click(smithHotbar0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{smithHotbar0: {}}, ingot)
	w.Click(smithAdditionSlot, 0, protocol.ClickModePickup)

	material, ok := registry.TrimMaterials[servertest.ItemID(t, "minecraft:iron_ingot")]
	if !ok {
		t.Fatal("the generated trim materials have none for iron")
	}
	trimmed := helmet
	trimmed.SetTrim(material, trimPatternOf(t, "minecraft:sentry_armor_trim_smithing_template"))
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		smithAdditionSlot: ingot,
		smithResultSlot:   trimmed,
	}, protocol.ItemStack{})

	w.Click(smithResultSlot, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		smithTemplateSlot: {},
		smithBaseSlot:     {},
		smithAdditionSlot: {},
		smithResultSlot:   {},
	}, trimmed)
	if !srv.AdvancementObtained("Testificate", "minecraft:adventure/trim_with_any_armor_pattern",
		"armor_trimmed_minecraft:sentry_armor_trim_smithing_template_smithing_trim") {
		t.Error("taking a sentry trim did not fire recipe_crafted for it")
	}
	w.Click(-999, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{}, protocol.ItemStack{})
	w.ExpectDrop(trimmed)

	w.GiveAndLay(srv, template, smithTemplateSlot)
	w.GiveAndLay(srv, trimmed, smithBaseSlot)
	w.GiveAndLay(srv, ingot, smithAdditionSlot)
	if got, told := smithingErrorProp(w); !told || got != 1 {
		t.Fatalf("the error property = %d (told %t), want the same trim explained", got, told)
	}
	servertest.ForgetWindowProps(w)

	copper := servertest.ItemStack(t, "minecraft:copper_ingot", 1)
	srv.GiveSlot("Testificate", player.HotbarSlot, copper)
	w.Drain()
	w.Click(smithHotbar0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{smithHotbar0: {}}, copper)
	copperMaterial, ok := registry.TrimMaterials[servertest.ItemID(t, "minecraft:copper_ingot")]
	if !ok {
		t.Fatal("the generated trim materials have none for copper")
	}
	retrimmed := helmet
	retrimmed.SetTrim(copperMaterial, trimPatternOf(t, "minecraft:sentry_armor_trim_smithing_template"))
	w.Click(smithAdditionSlot, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		smithAdditionSlot: copper,
		smithResultSlot:   retrimmed,
	}, ingot)
}
