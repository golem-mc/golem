package commands

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

// TestPlaceTemplateUnsupportedBlocksBecomeAir checks that the shape pass of a
// placed template turns blocks that cannot stay into air, not their water, and
// leaves a supported waterlogged block alone.
// vanilla: StructureTemplate.placeInWorld, StructureTemplate.updateShapeAtEdge
func TestPlaceTemplateUnsupportedBlocksBecomeAir(t *testing.T) {
	t.Parallel()
	palette := nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
		paletteEntry("minecraft:oak_hanging_sign", map[string]string{"rotation": "0", "attached": "false", "waterlogged": "true"}),
		paletteEntry("minecraft:amethyst_cluster", map[string]string{"facing": "down", "waterlogged": "true"}),
		paletteEntry("minecraft:bell", map[string]string{"attachment": "double_wall", "facing": "east"}),
		paletteEntry("minecraft:stone", nil),
		paletteEntry("minecraft:oak_stairs", map[string]string{"waterlogged": "true"}),
	}}
	blocks := nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
		templateBlock(0, 0, 0, 0, nil),
		templateBlock(1, 2, 0, 0, nil),
		templateBlock(2, 4, 0, 0, nil),
		templateBlock(3, 6, 0, 0, nil),
		templateBlock(4, 6, 1, 0, nil),
	}}
	tpl := nbt.Compound{"size": ints(7, 2, 1), "palette": palette, "blocks": blocks, "DataVersion": nbt.Int(4440)}
	srv, c := startPlaceWorldWith(t, map[string]nbt.Compound{"shapes": tpl})
	c.ChatCommand("place template test:shapes 10 150 10")
	expectPlaced(t, c, "commands.place.template.success", "test:shapes", 10, 150, 10)
	servertest.RunTicks(t, srv, 1)
	wantBlock(t, srv, 10, 150, 10, "minecraft:air", nil)
	wantBlock(t, srv, 12, 150, 10, "minecraft:air", nil)
	wantBlock(t, srv, 14, 150, 10, "minecraft:air", nil)
	wantBlock(t, srv, 16, 151, 10, "minecraft:oak_stairs", map[string]string{"waterlogged": "true"})
}

// TestPlaceTemplateWaterlogsThroughPlaceLiquid checks that a template placed
// over water gives its blocks the water through each block's placeLiquid: a
// double slab stays dry, and a lit campfire or candle goes out with its sound.
// vanilla: StructureTemplate.placeInWorld, SlabBlock.placeLiquid, CampfireBlock.placeLiquid, CandleBlock.placeLiquid
func TestPlaceTemplateWaterlogsThroughPlaceLiquid(t *testing.T) {
	t.Parallel()
	palette := nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
		paletteEntry("minecraft:oak_slab", map[string]string{"type": "double", "waterlogged": "false"}),
		paletteEntry("minecraft:campfire", map[string]string{"lit": "true", "waterlogged": "false"}),
		paletteEntry("minecraft:candle", map[string]string{"candles": "1", "lit": "true", "waterlogged": "false"}),
	}}
	blocks := nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
		templateBlock(0, 0, 0, 0, nil),
		templateBlock(1, 1, 0, 0, nil),
		templateBlock(2, 2, 0, 0, nil),
	}}
	tpl := nbt.Compound{"size": ints(3, 1, 1), "palette": palette, "blocks": blocks, "DataVersion": nbt.Int(4440)}
	srv, c := startPlaceWorldWith(t, map[string]nbt.Compound{"wet": tpl})
	c.ChatCommand("fill 4 70 4 6 70 4 water")
	servertest.RunTicks(t, srv, 1)
	servertest.HearTool(t, c)
	c.ChatCommand("place template test:wet 4 70 4")
	h := servertest.HearTool(t, c)
	wantBlock(t, srv, 4, 70, 4, "minecraft:oak_slab", map[string]string{"type": "double", "waterlogged": "false"})
	wantBlock(t, srv, 5, 70, 4, "minecraft:campfire", map[string]string{"lit": "false", "waterlogged": "true"})
	wantBlock(t, srv, 6, 70, 4, "minecraft:candle", map[string]string{"lit": "false", "waterlogged": "true"})
	if h.Sounds["minecraft:entity.generic.extinguish_fire"] != 1 || h.Sounds["minecraft:block.candle.extinguish"] != 1 {
		t.Errorf("heard %v, want one extinguish_fire and one candle.extinguish", h.Sounds)
	}
}
