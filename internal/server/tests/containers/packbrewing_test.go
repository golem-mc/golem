package containers

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestAPackAddsAndOverridesBrewingRecipes(t *testing.T) {
	t.Cleanup(func() { registry.ApplyPackRecipes(registry.PackRecipes{}) })
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	pack := filepath.Join(cfg.LevelName, "datapacks", "p")
	for file, body := range map[string]string{
		"data/minecraft/recipe/brewing/potion_water_sugar.json": `{"type":"minecraft:brewing",
			"input":{"item":"minecraft:brick"},"reagent":{"item":"minecraft:stick"},
			"output":{"id":"minecraft:glass_bottle"}}`,
		"pack.mcmeta": `{"pack":{"description":"p"}}`,
		"data/pk/recipe/brewing/sugar_water.json": `{"type":"minecraft:brewing",
			"input":{"item":"minecraft:potion","potion_contents":{"potions":"minecraft:water"}},
			"reagent":{"item":"minecraft:sugar"},
			"output":{"id":"minecraft:potion","components":{"minecraft:potion_contents":{"potion":"minecraft:swiftness"}}}}`,
		"data/minecraft/recipe/brewing/potion_awkward_sugar.json": `{"type":"minecraft:brewing",
			"input":{"item":"minecraft:potion","potion_contents":{"potions":"minecraft:awkward"}},
			"reagent":{"item":"minecraft:sugar"},
			"output":{"id":"minecraft:potion","components":{"minecraft:potion_contents":{"potion":"minecraft:strength"}}}}`,
		"data/pk/recipe/brewing/potion_reagent.json": `{"type":"minecraft:brewing",
			"input":{"item":"minecraft:potion","potion_contents":{"potions":"minecraft:water"}},
			"reagent":{"item":"minecraft:potion","potion_contents":{"potions":"minecraft:swiftness","effects":{"contains":[{"minecraft:speed":{"amplifier":0}}]}}},
			"output":{"id":"minecraft:potion","count":2,"components":{
				"minecraft:max_stack_size":16,
				"minecraft:custom_name":"Elixir",
				"minecraft:potion_contents":{
					"potion":"minecraft:swiftness",
					"custom_effects":[{"id":"minecraft:regeneration","amplifier":1,"duration":200}]
				}
			}}}`,
		"data/pk/recipe/brewing/over_max_stack.json": `{"type":"minecraft:brewing",
			"input":{"item":"minecraft:potion","potion_contents":{"potions":"minecraft:awkward"}},
			"reagent":{"item":"minecraft:potion","potion_contents":{"potions":"minecraft:swiftness"}},
			"output":{"id":"minecraft:potion","count":2}}`,
	} {
		path := filepath.Join(pack, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srv, w := servertest.OpenWindowed(t, cfg)
	placeBrewingStand(t, srv, w)
	if !srv.PlaceContainer(6, 64, 0, "minecraft:brewing_stand") {
		t.Fatal("could not place the second brewing stand")
	}
	for _, stand := range []struct {
		x      int32
		potion string
	}{{4, "water"}, {6, "awkward"}} {
		for slot, stack := range map[int]protocol.ItemStack{
			0: servertest.PotionBottle(t, "minecraft:potion", "minecraft:"+stand.potion),
			3: servertest.ItemStack(t, "minecraft:sugar", 1),
			4: servertest.ItemStack(t, "minecraft:blaze_powder", 1),
		} {
			if !srv.SetInventoryAt(stand.x, 64, 0, slot, stack) {
				t.Fatalf("could not fill stand %d slot %d", stand.x, slot)
			}
		}
	}
	servertest.HoldTicks(t, srv)
	servertest.RunTicks(t, srv, 1)
	for _, x := range []int32{4, 6} {
		if remaining, _, _ := srv.BrewingAt(x, 64, 0); remaining != 400 {
			t.Errorf("stand %d starts with %d ticks remaining, want 400", x, remaining)
		}
	}
	servertest.RunTicks(t, srv, 400)
	for _, stand := range []struct {
		x      int32
		potion string
	}{{4, "swiftness"}, {6, "strength"}} {
		got := srv.InventoryAt(stand.x, 64, 0)
		want := servertest.PotionBottle(t, "minecraft:potion", "minecraft:"+stand.potion)
		if len(got) != 5 || !got[0].Equal(want) || !got[3].Empty() {
			t.Errorf("stand %d holds %+v, want %s and spent sugar", stand.x, got, stand.potion)
		}
	}
	if !srv.SetInventoryAt(4, 64, 0, 0, protocol.ItemStack{}) {
		t.Fatal("could not empty the first stand")
	}
	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpenType(protocol.MenuBrewingStand, protocol.BlockEntityBrewingStand, 4, 64, 0)
	for _, entry := range []struct {
		item string
		slot int16
	}{{"minecraft:brick", 0}, {"minecraft:stick", 3}} {
		stack := servertest.ItemStack(t, entry.item, 1)
		w.SetCreativeSlot(36, stack)
		w.Click(32, 0, protocol.ClickModeQuickMove)
		w.ExpectClickResult(map[int16]protocol.ItemStack{entry.slot: stack, 32: {}}, protocol.ItemStack{})
	}
	w.CloseWindow()
	w.ExpectWindowZero()
	servertest.RunTicks(t, srv, 401)
	got := srv.InventoryAt(4, 64, 0)
	want := servertest.ItemStack(t, "minecraft:glass_bottle", 1)
	if len(got) != 5 || !got[0].Equal(want) || !got[3].Empty() {
		t.Error("the wildcard input did not brew a fresh glass bottle without potion data")
	}

	water := servertest.PotionBottle(t, "minecraft:potion", "minecraft:water")
	awkward := servertest.PotionBottle(t, "minecraft:potion", "minecraft:awkward")
	swiftness := servertest.PotionBottle(t, "minecraft:potion", "minecraft:swiftness")
	if !srv.SetInventoryAt(6, 64, 0, 0, water) || !srv.SetInventoryAt(6, 64, 0, 1, awkward) || !srv.SetInventoryAt(6, 64, 0, 3, water) {
		t.Fatal("could not fill stand 6 with water reagent")
	}
	servertest.RunTicks(t, srv, 1)
	if remaining, _, _ := srv.BrewingAt(6, 64, 0); remaining != 0 {
		t.Errorf("wrong potion reagent started brewing with %d ticks remaining, want 0", remaining)
	}
	if !srv.SetInventoryAt(6, 64, 0, 3, swiftness) {
		t.Fatal("could not fill stand 6 with swiftness reagent")
	}
	servertest.RunTicks(t, srv, 401)
	got = srv.InventoryAt(6, 64, 0)
	regenID, ok := registry.MobEffectID("minecraft:regeneration")
	if !ok {
		t.Fatal("missing regeneration effect")
	}
	wantElixir := servertest.ItemStack(t, "minecraft:potion", 2)
	wantElixir.SetMaxStackSize(16)
	wantElixir.CustomName = &protocol.Text{Text: "Elixir"}
	wantElixir.SetPotionContents(protocol.PotionContents{
		Potion: registry.MustPotion("minecraft:swiftness"),
		CustomEffects: []protocol.PotionEffectSpec{{
			ID:            regenID,
			Amplifier:     1,
			Duration:      200,
			ShowParticles: true,
			ShowIcon:      true,
		}},
	})
	if len(got) != 5 || !got[0].Equal(wantElixir) || !got[1].Empty() || !got[3].Empty() {
		t.Errorf("potion reagent brewed %+v, want slot 0 = %+v, slot 1 empty (over max stack), spent reagent", got, wantElixir)
	}
}
