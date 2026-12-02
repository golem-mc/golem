package commands

import (
	"fmt"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

// TestPlaceTemplateTickBookings uses the scheduled ticks saved before any
// simulation to check the placement hooks and the order of the edge pass.
// vanilla: StructureTemplate.placeInWorld, StructureTemplate.updateShapeAtEdge
func TestPlaceTemplateTickBookings(t *testing.T) {
	t.Parallel()
	palette := nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
		paletteEntry("minecraft:stone", nil),
		paletteEntry("minecraft:sand", nil),
		paletteEntry("minecraft:soul_sand", nil),
		paletteEntry("minecraft:bubble_column", map[string]string{"drag": "true"}),
		paletteEntry("minecraft:repeater", map[string]string{"facing": "north", "powered": "true"}),
		paletteEntry("minecraft:observer", map[string]string{"facing": "east"}),
		paletteEntry("minecraft:observer", map[string]string{"facing": "north"}),
		paletteEntry("minecraft:observer", map[string]string{"facing": "west"}),
	}}
	blocks := nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
		templateBlock(0, 0, 0, 0, nil), templateBlock(1, 0, 1, 0, nil),
		templateBlock(2, 2, 0, 0, nil), templateBlock(3, 2, 1, 0, nil),
		templateBlock(0, 4, 0, 0, nil), templateBlock(4, 4, 1, 0, nil),
		templateBlock(5, 3, 1, 2, nil), templateBlock(6, 1, 2, 2, nil),
		templateBlock(5, 0, 3, 2, nil), templateBlock(7, 1, 3, 2, nil),
	}}
	tpl := nbt.Compound{"size": ints(5, 4, 3), "palette": palette, "blocks": blocks, "DataVersion": nbt.Int(4440)}
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"
	cfg.LevelName = t.TempDir()
	writePlaceTemplates(t, cfg.LevelName, map[string]nbt.Compound{"bookings": tpl})
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"),
		func(s *server.Server) { servertest.FreezeUntilHeld(t, s) })
	servertest.HoldTicks(t, srv)
	srv.SetTickFrozen(true)
	c.ChatCommand("place template test:bookings 10 70 10")
	expectPlaced(t, c, "commands.place.template.success", "test:bookings", 10, 70, 10)
	c.ChatCommand("save-all flush")
	servertest.ExpectFeedbackSoon(t, c, nil, "commands.save.success")
	ticks := readChunkBlockTicks(t, cfg.LevelName, 0, 0)
	for _, want := range []struct {
		id             string
		x, y, z, delay int32
	}{
		{"minecraft:sand", 10, 71, 10, 2},
		{"minecraft:bubble_column", 12, 71, 10, 5},
		{"minecraft:repeater", 14, 71, 10, 2},
	} {
		if !hasBlockTick(ticks, want.id, want.x, want.y, want.z, want.delay) {
			t.Errorf("missing %s tick at (%d,%d,%d) in %d ticks", want.id, want.x, want.y, want.z, want.delay)
		}
	}
	checkObservers := func(ticks []nbt.Compound, exposed, facing []int32) {
		t.Helper()
		var exposedOrder, facingOrder []int32
		for _, tick := range ticks {
			if id, _ := nbt.Get[nbt.String](tick, "i"); id == "minecraft:observer" {
				x, _ := nbt.IntField(tick, "x")
				y, _ := nbt.IntField(tick, "y")
				if y == 73 {
					facingOrder = append(facingOrder, x)
				} else {
					exposedOrder = append(exposedOrder, x)
				}
			}
		}
		if !slices.Equal(exposedOrder, exposed) || !slices.Equal(facingOrder, facing) {
			t.Errorf("observer order = %v and %v, want %v and %v", exposedOrder, facingOrder, exposed, facing)
		}
	}
	step := func(n int) {
		t.Helper()
		c.ChatCommand(fmt.Sprintf("tick step %d", n))
		servertest.ExpectFeedbackSoon(t, c, nil, "commands.tick.step.success", servertest.ItemNumber(int64(n)))
		servertest.RunTicks(t, srv, n)
	}
	checkObservers(ticks, []int32{11, 13}, []int32{10, 11})
	wantBlock(t, srv, 14, 71, 10, "minecraft:repeater", map[string]string{"powered": "true"})
	step(2)
	wantBlock(t, srv, 14, 71, 10, "minecraft:repeater", map[string]string{"powered": "false"})
	wantBlock(t, srv, 11, 72, 12, "minecraft:observer", map[string]string{"powered": "true"})
	wantBlock(t, srv, 13, 71, 12, "minecraft:observer", map[string]string{"powered": "true"})
	// The first face-to-face observer's shape update books the second's
	// turn-off ahead of its own, while the second's current visit is waiting.
	c.ChatCommand("save-all flush")
	servertest.ExpectFeedbackSoon(t, c, nil, "commands.save.success")
	checkObservers(readChunkBlockTicks(t, cfg.LevelName, 0, 0), []int32{11, 13}, []int32{11, 10})
	step(3)
	wantBlock(t, srv, 12, 71, 10, "minecraft:bubble_column", map[string]string{"drag": "false"})
	c.Disconnect()
}
