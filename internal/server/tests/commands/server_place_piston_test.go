package commands

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

// pistonPairTemplate is two sticky up-facing pistons at x=0,1 with slime on
// top and a redstone block beside each, all one placement.
func pistonPairTemplate() nbt.Compound {
	palette := nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
		paletteEntry("minecraft:sticky_piston", map[string]string{"facing": "up", "extended": "false"}),
		paletteEntry("minecraft:slime_block", nil),
		paletteEntry("minecraft:redstone_block", nil),
	}}
	blocks := nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
		templateBlock(0, 0, 0, 0, nil),
		templateBlock(2, 0, 0, 1, nil),
		templateBlock(0, 1, 0, 0, nil),
		templateBlock(2, 1, 0, 1, nil),
		templateBlock(1, 0, 1, 0, nil),
		templateBlock(1, 1, 1, 0, nil),
	}}
	return nbt.Compound{
		"size": ints(2, 2, 2), "palette": palette, "blocks": blocks, "DataVersion": nbt.Int(4440),
	}
}

// TestPlaceTemplateFiresThePistonBesideTheFirstCellFirst checks that a
// placement's neighbour updates run after every cell is placed, in cell
// order, so the first cell's update reaches the second piston before the
// second cell's reaches the first: the east piston's event is queued first
// and the slime it pushes carries the west piston away.
// vanilla: StructureTemplate.placeInWorld
func TestPlaceTemplateFiresThePistonBesideTheFirstCellFirst(t *testing.T) {
	t.Parallel()
	srv, c := startPlaceWorldWith(t, map[string]nbt.Compound{"pair": pistonPairTemplate()})
	c.ChatCommand("place template test:pair 10 70 10")
	extended := func(x int32) string {
		name, props := servertest.StateProps(srv.BlockAt(x, 70, 10))
		if name != "minecraft:sticky_piston" {
			return name
		}
		return props["extended"]
	}
	expectPlaced(t, c, "commands.place.template.success", "test:pair", 10, 70, 10)
	servertest.UntilTicks(t, srv, 40, "the east piston extending", func() bool { return extended(11) == "true" })
	if got := extended(11); got != "true" {
		t.Errorf("east piston is %q, want extended", got)
	}
	if got := extended(10); got != "minecraft:air" {
		t.Errorf("west piston is %q, want air: the east piston fired first and carried it off", got)
	}
	c.Disconnect()
}

// TestPlaceTemplateWaterSourceFlows checks that a placed template's water
// cell books its own fluid tick, so it spreads to the air beside it.
// vanilla: StructureTemplate.placeInWorld, Level.setBlock
func TestPlaceTemplateWaterSourceFlows(t *testing.T) {
	t.Parallel()
	palette := nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
		paletteEntry("minecraft:water", map[string]string{"level": "0"}),
	}}
	blocks := nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{templateBlock(0, 0, 0, 0, nil)}}
	tpl := nbt.Compound{"size": ints(1, 1, 1), "palette": palette, "blocks": blocks, "DataVersion": nbt.Int(4440)}
	srv, c := startPlaceWorldWith(t, map[string]nbt.Compound{"water": tpl})
	c.ChatCommand("place template test:water 10 70 10")
	expectPlaced(t, c, "commands.place.template.success", "test:water", 10, 70, 10)
	servertest.UntilTicks(t, srv, 60, "the water spreading", func() bool {
		name, _ := servertest.StateProps(srv.BlockAt(11, 70, 10))
		return name == "minecraft:water"
	})
	if name, _ := servertest.StateProps(srv.BlockAt(11, 70, 10)); name != "minecraft:water" {
		t.Errorf("block beside the template's water is %q, want water", name)
	}
	c.Disconnect()
}

// downAndWestPistonPairTemplate is the 4x4 door's contested piston pair: a
// west-facing piston fed by an east-facing observer looking into air, and a
// down-facing piston QC-powered via an up-facing sticky piston fed by an
// east-facing observer whose watched neighbour is placed after it.
func downAndWestPistonPairTemplate() nbt.Compound {
	palette := nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
		paletteEntry("minecraft:piston", map[string]string{"facing": "west", "extended": "false"}),
		paletteEntry("minecraft:observer", map[string]string{"facing": "east", "powered": "false"}),
		paletteEntry("minecraft:piston", map[string]string{"facing": "down", "extended": "false"}),
		paletteEntry("minecraft:sticky_piston", map[string]string{"facing": "up", "extended": "false"}),
		paletteEntry("minecraft:observer", map[string]string{"facing": "down", "powered": "false"}),
	}}
	blocks := nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
		templateBlock(0, 2, 0, 0, nil),
		templateBlock(1, 3, 0, 0, nil),
		templateBlock(2, 1, 1, 0, nil),
		templateBlock(3, 1, 2, 0, nil),
		templateBlock(1, 2, 2, 0, nil),
		templateBlock(4, 3, 2, 0, nil),
	}}
	return nbt.Compound{
		"size": ints(4, 3, 1), "palette": palette, "blocks": blocks, "DataVersion": nbt.Int(4554),
	}
}

// TestPlaceTemplateDownPistonFiresBeforeWestPiston checks that a template's
// per-cell shape pass runs as each block is written, so an observer whose
// watched neighbour lands later in the same template books its pulse ahead of
// an earlier observer whose watched cell is air (booked in the post-placement
// updateFromNeighbourShapes pass). At tick 2, the down-facing piston takes the
// contested cell ahead of the west-facing piston, as on vanilla 26.3.
// vanilla: StructureTemplate.placeInWorld, Level.setBlock
func TestPlaceTemplateDownPistonFiresBeforeWestPiston(t *testing.T) {
	t.Parallel()
	srv, c := startPlaceWorldWith(t, map[string]nbt.Compound{"pair4x4": downAndWestPistonPairTemplate()})
	servertest.HoldTicks(t, srv)

	c.ChatCommand("place template test:pair4x4 10 70 10")
	expectPlaced(t, c, "commands.place.template.success", "test:pair4x4", 10, 70, 10)

	servertest.RunTicks(t, srv, 2)
	if name, props := servertest.StateProps(srv.BlockAt(11, 71, 10)); name != "minecraft:piston" || props["extended"] != "true" {
		t.Errorf("down piston at (1,1,0) = %s %v, want extended=true", name, props)
	}
	if name, props := servertest.StateProps(srv.BlockAt(12, 70, 10)); name != "minecraft:piston" || props["extended"] != "false" {
		t.Errorf("west piston at (2,0,0) = %s %v, want extended=false", name, props)
	}
	if name, props := servertest.StateProps(srv.BlockAt(11, 70, 10)); name != "minecraft:moving_piston" || props["facing"] != "down" {
		t.Errorf("contested cell at (1,0,0) = %s %v, want moving_piston[facing=down]", name, props)
	}
	c.Disconnect()
}
