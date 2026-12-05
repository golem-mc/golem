package containers

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func shulkerTagPackConfig(t *testing.T) *config.Config {
	t.Helper()
	t.Cleanup(func() {
		registry.ApplyPackTags(nil)
		registry.ApplyPackRegistries(nil)
		registry.ApplyPackRecipes(registry.PackRecipes{})
	})
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	pack := filepath.Join(cfg.LevelName, "datapacks", "p")
	for file, body := range map[string]string{
		"pack.mcmeta": `{"pack":{"description":"p"}}`,
		"data/minecraft/tags/item/shulker_boxes.json": `{"replace":true,"values":["minecraft:stone"]}`,
	} {
		path := filepath.Join(pack, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return cfg
}

func TestAPackShulkerBoxesTagKeepsContainerRestrictions(t *testing.T) {
	srv, w := servertest.OpenWindowed(t, shulkerTagPackConfig(t))
	if !registry.Item(servertest.ItemID(t, "minecraft:stone")).InTag(registry.ItemTagIDShulkerBoxes) {
		t.Fatal("the pack did not replace the tag")
	}
	box := servertest.ItemStack(t, "minecraft:shulker_box", 1)
	stone := servertest.ItemStack(t, "minecraft:stone", 1)

	srv.SetBlock(4, 64, 0, registry.MustState("minecraft:shulker_box", nil))
	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpen(protocol.MenuShulkerBox, true, 4, 64, 0)
	for _, tc := range []struct {
		name    string
		carried protocol.ItemStack
		in      bool
	}{{"shulker box", box, false}, {"stone", stone, true}} {
		pick := func() {
			srv.GiveSlot("Testificate", player.HotbarSlot, tc.carried)
			w.Click(54, 0, protocol.ClickModePickup)
			w.ExpectClickResult(map[int16]protocol.ItemStack{54: {}}, tc.carried)
		}

		pick()
		w.Click(0, 0, protocol.ClickModePickup)
		if tc.in {
			w.ExpectClickResult(map[int16]protocol.ItemStack{0: tc.carried}, protocol.ItemStack{})
		} else {
			w.ExpectClickResult(map[int16]protocol.ItemStack{}, tc.carried)
		}

		if !tc.in {
		} else {
			pick()
		}
		srv.GiveSlot("Testificate", player.HotbarSlot+1, rawBundle(t))
		w.Click(55, 0, protocol.ClickModePickup)
		if tc.in {
			w.ExpectClickResult(map[int16]protocol.ItemStack{55: rawBundle(t, tc.carried)}, protocol.ItemStack{})
		} else {
			w.ExpectClickResult(map[int16]protocol.ItemStack{}, tc.carried)
			w.Click(54, 0, protocol.ClickModePickup)
			w.ExpectClickResult(map[int16]protocol.ItemStack{54: tc.carried}, protocol.ItemStack{})
		}
	}
}
