package redstone

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// vanilla: Blocks.GLASS, ShulkerBoxBlock.getShape, BlockBehaviour.isRedstoneConductor
func TestShulkerBoxTagDoesNotChangeRedstoneConduction(t *testing.T) {
	t.Cleanup(func() { registry.ApplyPackTags(nil); registry.ApplyPackRegistries(nil) })
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	servertest.WritePackFile(t, cfg, "shulker", "minecraft/tags/block/shulker_boxes.json",
		`{"replace":true,"values":["minecraft:glass"]}`)
	srv, w := servertest.OpenWindowedOps(t, cfg)
	servertest.HoldTicks(t, srv)
	if tag := registry.BlockTagOf(registry.TagShulkerBoxes); !registry.BlockGlass.InTag(tag) || registry.BlockShulkerBox.InTag(tag) {
		t.Fatal("the pack did not replace the shulker boxes block tag")
	}

	servertest.Setblock(t, w.Client, 4, 64, 0, "redstone_torch")
	servertest.Setblock(t, w.Client, 5, 64, 0, "stone")
	servertest.Setblock(t, w.Client, 4, 65, 0, "glass")
	servertest.Setblock(t, w.Client, 5, 65, 0, "redstone_wire")
	servertest.RunTicks(t, srv, 3)
	expectPower := func(power string) {
		t.Helper()
		servertest.ExpectBlockNamed(t, srv, 5, 65, 0, "minecraft:redstone_wire", map[string]string{"power": power})
	}
	expectPower("0")

	servertest.Setblock(t, w.Client, 4, 65, 0, "shulker_box[facing=up]")
	expectPower("15")
	w.UseBlock(4, 65, 0)
	w.ExpectContainerOpen(protocol.MenuShulkerBox, true, 4, 65, 0)
	w.Settle() // The server sends the menu before it starts the lid animation.
	servertest.RunTicks(t, srv, 2)
	expectPower("0")
}
