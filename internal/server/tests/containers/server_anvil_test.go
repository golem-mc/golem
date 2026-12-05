package containers

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestAnAnvilMendsWithAnEnchantedMaterialAndLeavesItsMagic(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.SurvivalTestConfig())

	w.OpenAnvil(srv)

	sword := servertest.ItemStack(t, "minecraft:diamond_sword", 1)
	sword.Damage = 780
	srv.GiveSlot("Testificate", player.HotbarSlot, sword)
	w.Drain()
	w.Click(30, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{30: {}}, sword)
	w.Click(0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{0: sword}, protocol.ItemStack{})

	sharpness, ok := registry.EnchantmentID("minecraft:sharpness")
	if !ok {
		t.Fatal("no sharpness enchantment")
	}
	diamond := servertest.ItemStack(t, "minecraft:diamond", 1)
	diamond.Enchantments = map[int32]int32{sharpness: 5}
	srv.GiveSlot("Testificate", player.HotbarSlot, diamond)
	w.Drain()
	w.Click(30, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{30: {}}, diamond)
	w.Click(1, 0, protocol.ClickModePickup)
	mended := sword
	mended.Damage = 390
	mended.RepairCost = 1
	w.ExpectClickResult(map[int16]protocol.ItemStack{1: diamond, 2: mended}, protocol.ItemStack{})
}

func TestAnvilUnchangedHoverName(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalTestConfig()
	cfg.ViewDistance = config.MinDistance
	cfg.SimulationDistance = config.MinDistance
	srv, w := servertest.OpenWindowed(t, cfg)
	w.OpenAnvil(srv)

	var held protocol.ItemStack
	parked := int16(30)
	put := func(stack protocol.ItemStack) {
		t.Helper()
		if !held.Empty() {
			w.Click(0, 0, protocol.ClickModePickup)
			w.ExpectClickResult(map[int16]protocol.ItemStack{0: {}}, held)
			parked++
			w.Click(parked, 0, protocol.ClickModePickup)
			w.ExpectClickResult(map[int16]protocol.ItemStack{parked: held}, protocol.ItemStack{})
		}
		srv.GiveSlot("Testificate", player.HotbarSlot, stack)
		w.Drain()
		w.Click(30, 0, protocol.ClickModePickup)
		w.ExpectClickResult(map[int16]protocol.ItemStack{30: {}}, stack)
		w.Click(0, 0, protocol.ClickModePickup)
		w.ExpectClickResult(map[int16]protocol.ItemStack{0: stack}, protocol.ItemStack{})
		held = stack
	}

	steak := servertest.ItemStack(t, "minecraft:diamond_sword", 1)
	steak.CustomName = &protocol.Text{Translate: "item.minecraft.cooked_beef"}
	put(steak)
	w.RenameInAnvil("Steak", protocol.ItemStack{}, 0)
	renamed := steak
	renamed.CustomName = &protocol.Text{Text: "Steaks"}
	w.RenameInAnvil("Steaks", renamed, 1)
	w.RenameInAnvil("Steak", protocol.ItemStack{}, 0)

	put(servertest.ItemStack(t, "minecraft:diamond_sword", 1))
	w.RenameInAnvil("Diamond Sword", protocol.ItemStack{}, 0)

	brew := servertest.ItemStack(t, "minecraft:potion", 1)
	brew.Remove(protocol.DataComponentPotionContents)
	brew.SetItemName(protocol.Text{Text: "Brew"})
	put(brew)
	w.RenameInAnvil("Brew", protocol.ItemStack{}, 0)
	renamedBrew := brew
	renamedBrew.CustomName = &protocol.Text{Text: "Uncraftable Potion"}
	w.RenameInAnvil("Uncraftable Potion", renamedBrew, 1)
}

func TestAnvilClampsInputDamage(t *testing.T) {
	t.Parallel()
	pickaxe := func(damage int32) protocol.ItemStack {
		s := servertest.ItemStack(t, "minecraft:iron_pickaxe", 1)
		s.SetDamage(damage)
		return s
	}
	ingot := servertest.ItemStack(t, "minecraft:iron_ingot", 1)

	run := func(t *testing.T, first, second, want protocol.ItemStack, levels int32) {
		t.Parallel()
		cfg := servertest.SurvivalTestConfig()
		cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
		srv, w := servertest.OpenWindowed(t, cfg)
		w.OpenAnvil(srv)
		srv.SetExperienceLevels("Testificate", 10)
		for slot, stack := range []protocol.ItemStack{first, second} {
			srv.GiveSlot("Testificate", player.HotbarSlot, stack)
			w.Drain()
			w.Click(30, 0, protocol.ClickModePickup)
			w.ExpectClickResult(map[int16]protocol.ItemStack{30: {}}, stack)
			w.Click(int16(slot), 0, protocol.ClickModePickup)
			corrected := map[int16]protocol.ItemStack{int16(slot): stack}
			if slot == 1 {
				corrected[2] = want
			}
			w.ExpectClickResult(corrected, protocol.ItemStack{})
		}
		w.Click(2, 0, protocol.ClickModePickup)
		w.ExpectClickResult(map[int16]protocol.ItemStack{0: {}, 1: {}, 2: {}}, want)
		if got := srv.ExperienceLevels("Testificate"); got != levels {
			t.Errorf("levels after the take = %d, want %d", got, levels)
		}
	}

	mended := pickaxe(188)
	mended.RepairCost = 1
	t.Run("ingot", func(t *testing.T) { run(t, pickaxe(400), ingot, mended, 9) })

	combined := pickaxe(220)
	combined.RepairCost = 1
	t.Run("raw400+250", func(t *testing.T) { run(t, pickaxe(400), pickaxe(250), combined, 8) })
	t.Run("raw250+400", func(t *testing.T) { run(t, pickaxe(250), pickaxe(400), combined, 8) })
}
