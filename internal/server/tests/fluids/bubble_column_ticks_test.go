package fluids

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// vanilla: LiquidBlock.tryScheduleBubbleBlockColumn, BubbleColumnBlock.updateShape, ServerLevel.tickBlock
func TestBubbleColumnUsesItsOwnScheduledCheck(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		waterAge      int
		lastBubbleAge int
	}{
		{name: "water check due after column check", waterAge: 1, lastBubbleAge: 4},
		{name: "water check due before column check", waterAge: 18, lastBubbleAge: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Builder", servertest.OpsListing(t, "Builder"))
			servertest.HoldTicks(t, srv)
			const x, y, z = 8, 70, 8
			for _, side := range [][2]int32{{x - 1, z}, {x + 1, z}, {x, z - 1}, {x, z + 1}} {
				if !srv.SetBlock(side[0], y, side[1], registry.BlockStone.DefaultState()) {
					t.Fatal("could not enclose the water cell")
				}
			}
			servertest.Setblock(t, c, x, y-1, z, "soul_sand")
			servertest.Setblock(t, c, x, y, z, "water")
			servertest.RunTicks(t, srv, tc.waterAge)
			servertest.Setblock(t, c, x, y, z, "bubble_column[drag=false]")
			servertest.Setblock(t, c, x, y-1, z, "stone")

			up := registry.MustState("minecraft:bubble_column", map[string]string{"drag": "false"})
			servertest.RunTicks(t, srv, tc.lastBubbleAge)
			if got := srv.BlockAt(x, y, z); got != up {
				t.Fatalf("block %d ticks after removing the base = %s, want upward bubble column", tc.lastBubbleAge, registry.BlockOf(got).Name())
			}
			servertest.RunTicks(t, srv, 5-tc.lastBubbleAge)
			if got := srv.BlockAt(x, y, z); got != registry.BlockWater.DefaultState() {
				t.Errorf("block 5 ticks after removing the base = %s, want water source", registry.BlockOf(got).Name())
			}
		})
	}
}
