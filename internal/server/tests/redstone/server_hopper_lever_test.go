package redstone

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func TestHopperEnabledChangeShapeUpdates(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	servertest.HoldTicks(t, srv)

	type place struct {
		x, y, z int32
		block   string
	}
	type want struct {
		x, y, z int32
		name    string
		props   map[string]string
	}
	rows := []struct {
		name    string
		places  []place
		act     func(dz int32)
		wants   []want
		dropped string
		drops   int
	}{
		{"comparator toggle turns a facing attached stem back", []place{
			{5, 64, 0, "comparator[facing=north]"},
			{5, 64, 1, "attached_pumpkin_stem[facing=north] strict"},
		}, func(dz int32) {
			c.UseBlock(5, 64, dz)
			c.AwaitBlockState(5, 64, dz, servertest.MustState(t, "minecraft:comparator", map[string]string{"facing": "north", "mode": "subtract"}))
		}, []want{
			{5, 64, 0, "minecraft:comparator", map[string]string{"mode": "subtract"}},
			{5, 64, 1, "minecraft:pumpkin_stem", map[string]string{"age": "7"}},
		}, "minecraft:pumpkin_seeds", 0},
		{"drops a floor lever", []place{
			{5, 64, 0, "hopper[facing=down,enabled=true]"},
			{5, 65, 0, "lever[face=floor,facing=north,powered=true]"},
		}, nil, []want{
			{5, 65, 0, "minecraft:air", nil},
			{5, 64, 0, "minecraft:hopper", map[string]string{"enabled": "true"}},
		}, "minecraft:lever", 1},
		{"keeps a side comparator", []place{
			{5, 70, 0, "hopper[facing=down,enabled=true]"},
			{6, 70, 0, "comparator[facing=north] strict"},
			{4, 70, 0, "redstone_block"},
		}, nil, []want{
			{5, 70, 0, "minecraft:hopper", map[string]string{"enabled": "false"}},
			{6, 70, 0, "minecraft:comparator", nil},
		}, "minecraft:comparator", 0},
		{"stem conversion keeps the rail", []place{
			{5, 70, 0, "hopper[facing=down,enabled=true]"},
			{5, 69, 1, "farmland"},
			{5, 70, 1, "attached_pumpkin_stem[facing=north] strict"},
			{6, 70, 1, "rail strict"},
			{4, 70, 0, "redstone_block"},
		}, nil, []want{
			{5, 70, 0, "minecraft:hopper", map[string]string{"enabled": "false"}},
			{5, 70, 1, "minecraft:pumpkin_stem", map[string]string{"age": "7"}},
			{6, 70, 1, "minecraft:rail", nil},
		}, "minecraft:rail", 0},
		{"lichen trim keeps the rail", []place{
			{5, 70, 0, "hopper[facing=down,enabled=true]"},
			{5, 71, 1, "stone"},
			{5, 71, 0, "glow_lichen[down=true,south=true] strict"},
			{6, 71, 0, "rail strict"},
			{4, 70, 0, "redstone_block"},
		}, nil, []want{
			{5, 70, 0, "minecraft:hopper", map[string]string{"enabled": "false"}},
			{5, 71, 0, "minecraft:glow_lichen", map[string]string{"down": "false", "south": "true"}},
			{6, 71, 0, "minecraft:rail", nil},
		}, "minecraft:rail", 0},
	}
	for i, row := range rows {
		dz := int32(i) * 10
		t.Run(row.name, func(t *testing.T) {
			for _, p := range row.places {
				servertest.Setblock(t, c, p.x, p.y, p.z+dz, p.block)
			}
			if row.act != nil {
				row.act(dz)
			}
			for _, w := range row.wants {
				servertest.ExpectBlockNamed(t, srv, w.x, w.y, w.z+dz, w.name, w.props)
			}
			if n := countDropped(srv.ItemsInDimension(world.DimensionName), row.dropped); n != row.drops {
				t.Fatalf("dropped %s = %d, want %d", row.dropped, n, row.drops)
			}
		})
	}
}

// A comparator whose lower neighbour's mode toggle shape-updates the comparator
// above it loses its support: it drops with the break event.
// vanilla: ComparatorBlock.updateShape, Block.destroyBlock
func TestStackedComparatorBreakShowsBreakEvent(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	servertest.HoldTicks(t, srv)
	servertest.Setblock(t, c, 5, 64, 0, "comparator[facing=north]")
	servertest.Setblock(t, c, 5, 65, 0, "comparator[facing=north] strict")
	c.UseBlock(5, 64, 0)
	got := c.ReadBreak(5, 65, 0, func(b servertest.BreakWire) bool {
		return b.Air && len(b.Drops) == 1
	})
	if !got.Air || !got.BlockEventSeen {
		t.Fatalf("upper comparator air=%v breakEvent=%v, want both", got.Air, got.BlockEventSeen)
	}
	if registry.BlockOf(got.BlockEventData) != registry.BlockComparator {
		t.Fatalf("break event data is block %d, want comparator", registry.BlockOf(got.BlockEventData))
	}
}
