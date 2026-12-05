package blocks

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func railPlayer(t *testing.T, srv *server.Server, c *servertest.Client, rail string, n int32) {
	t.Helper()
	c.MoveTo(0.5, 64, 3.5, 0, 60)
	c.Settle()
	srv.GiveSlot("Builder", player.HotbarSlot, protocol.ItemStack{ItemID: servertest.MustItemID(t, rail), Count: n})
}

func TestPlacingARailBesideARailLinesUpWithIt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		rail string
	}{
		{"a plain rail", "minecraft:rail"},
		{"a powered rail", "minecraft:powered_rail"},
		{"a detector rail", "minecraft:detector_rail"},
		{"an activator rail", "minecraft:activator_rail"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Builder")
			railPlayer(t, srv, c, tc.rail, 2)
			if !srv.SetBlock(3, 64, 3, servertest.MustState(t, tc.rail, nil)) {
				t.Fatal("the standing rail's chunk is not loaded")
			}
			c.PlaceBlock(2, 63, 3, protocol.FaceTop)
			c.ExpectBlockAck()

			servertest.ExpectBlockNamed(t, srv, 2, 64, 3, tc.rail, map[string]string{"shape": "east_west"})
			servertest.ExpectBlockNamed(t, srv, 3, 64, 3, tc.rail, map[string]string{"shape": "east_west"})
		})
	}
}

func TestBreakingASignalSourceBesideARailJunctionReshapesIt(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Builder")
	railPlayer(t, srv, c, "minecraft:rail", 1)
	for _, pos := range [][3]int32{{2, 64, 2}, {2, 64, 3}, {2, 64, 4}, {3, 64, 3}} {
		if !srv.SetBlock(pos[0], pos[1], pos[2], servertest.MustState(t, "minecraft:rail", nil)) {
			t.Fatalf("the rail at (%d, %d, %d) did not stand", pos[0], pos[1], pos[2])
		}
	}
	if !srv.SetBlock(1, 64, 3, servertest.MustState(t, "minecraft:redstone_block", nil)) {
		t.Fatal("the redstone block's chunk is not loaded")
	}
	servertest.ExpectBlockNamed(t, srv, 2, 64, 3, "minecraft:rail",
		map[string]string{"shape": "north_south"})

	c.BreakBlock(1, 64, 3)
	c.ExpectBlockAck()

	servertest.ExpectBlockNamed(t, srv, 2, 64, 3, "minecraft:rail",
		map[string]string{"shape": "south_east"})
	servertest.ExpectBlockNamed(t, srv, 3, 64, 3, "minecraft:rail",
		map[string]string{"shape": "east_west"})
}

func TestLeverPowersNinePoweredRailsOfTen(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	for x := int32(2); x <= 11; x++ {
		servertest.Setblock(t, c, x, 64, 0, "powered_rail")
	}
	for x := int32(2); x <= 11; x++ {
		servertest.ExpectBlockNamed(t, srv, x, 64, 0, "minecraft:powered_rail",
			map[string]string{"shape": "east_west"})
	}

	servertest.Setblock(t, c, 1, 64, 0, "lever[face=floor,facing=north]")
	lit, _ := registry.FindState("minecraft:powered_rail", map[string]string{"shape": "east_west", "powered": "true"})
	unpowered, _ := registry.FindState("minecraft:powered_rail", map[string]string{"shape": "east_west", "powered": "false"})
	c.UseBlock(1, 64, 0)
	servertest.WaitForTicks(t, srv, 60, func() bool {
		return srv.BlockAt(10, 64, 0) == lit
	}, "the line's eighth rail past the lever's never lit")
	for x := int32(2); x <= 10; x++ {
		servertest.ExpectBlockNamed(t, srv, x, 64, 0, "minecraft:powered_rail",
			map[string]string{"powered": "true"})
	}
	servertest.ExpectBlockNamed(t, srv, 11, 64, 0, "minecraft:powered_rail",
		map[string]string{"powered": "false"})

	c.UseBlock(1, 64, 0)
	servertest.WaitForTicks(t, srv, 60, func() bool {
		return srv.BlockAt(10, 64, 0) == unpowered
	}, "the lit line never went back down")
	for x := int32(2); x <= 11; x++ {
		servertest.ExpectBlockNamed(t, srv, x, 64, 0, "minecraft:powered_rail",
			map[string]string{"powered": "false"})
	}
}

func TestActivatorRailsPowerTheirOwnLinesOnly(t *testing.T) {
	t.Parallel()
	t.Run("activator line", func(t *testing.T) {
		t.Parallel()
		srv, c := servertest.AttachActor(t)

		for x := int32(1); x <= 10; x++ {
			servertest.Setblock(t, c, x, 64, 3, "activator_rail")
		}
		servertest.Setblock(t, c, 0, 64, 3, "redstone_block")
		for x := int32(1); x <= 9; x++ {
			servertest.ExpectBlockNamed(t, srv, x, 64, 3, "minecraft:activator_rail",
				map[string]string{"powered": "true"})
		}
		servertest.ExpectBlockNamed(t, srv, 10, 64, 3, "minecraft:activator_rail",
			map[string]string{"powered": "false"})
	})
	t.Run("powered seam", func(t *testing.T) {
		t.Parallel()
		srv, c := servertest.AttachActor(t)

		for x := int32(12); x <= 16; x++ {
			servertest.Setblock(t, c, x, 64, 4, "powered_rail")
		}
		servertest.Setblock(t, c, 11, 64, 4, "redstone_block")
		servertest.Setblock(t, c, 17, 64, 4, "activator_rail")
		servertest.Setblock(t, c, 18, 64, 4, "activator_rail")
		for x := int32(12); x <= 16; x++ {
			servertest.ExpectBlockNamed(t, srv, x, 64, 4, "minecraft:powered_rail",
				map[string]string{"powered": "true"})
		}
		for x := int32(17); x <= 18; x++ {
			servertest.ExpectBlockNamed(t, srv, x, 64, 4, "minecraft:activator_rail",
				map[string]string{"powered": "false"})
		}
	})
}

func TestAPoweredRailSlopeCarriesPowerToBothEnds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		low   [3]int32
		slope [3]int32
		high  [3]int32
		feed  [3]int32
		shape string
	}{
		{
			name:  "south slope",
			low:   [3]int32{20, 64, 40},
			slope: [3]int32{20, 64, 41},
			high:  [3]int32{20, 65, 42},
			feed:  [3]int32{19, 64, 40},
			shape: "ascending_south",
		},
		{
			name:  "north slope",
			low:   [3]int32{20, 64, 42},
			slope: [3]int32{20, 64, 41},
			high:  [3]int32{20, 65, 40},
			feed:  [3]int32{19, 64, 42},
			shape: "ascending_north",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.AttachActor(t)

			servertest.Setblock(t, c, tc.high[0], tc.high[1]-1, tc.high[2], "stone")
			servertest.Setblock(t, c, tc.low[0], tc.low[1], tc.low[2], "powered_rail")
			servertest.Setblock(t, c, tc.high[0], tc.high[1], tc.high[2], "powered_rail")
			servertest.Setblock(t, c, tc.slope[0], tc.slope[1], tc.slope[2], "powered_rail")
			servertest.ExpectBlockNamed(t, srv, tc.slope[0], tc.slope[1], tc.slope[2],
				"minecraft:powered_rail", map[string]string{"shape": tc.shape})

			servertest.Setblock(t, c, tc.feed[0], tc.feed[1], tc.feed[2], "redstone_block")

			for _, p := range [][3]int32{tc.low, tc.slope, tc.high} {
				servertest.ExpectBlockNamed(t, srv, p[0], p[1], p[2], "minecraft:powered_rail",
					map[string]string{"powered": "true"})
			}
		})
	}
}

func TestAnActivatorRailGoesWithItsSupport(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 4, 64, 3, "stone")
	servertest.Setblock(t, c, 4, 65, 3, "activator_rail")
	servertest.ExpectBlockNamed(t, srv, 4, 65, 3, "minecraft:activator_rail", nil)

	servertest.Setblock(t, c, 4, 64, 3, "air")
	if got := srv.BlockAt(4, 65, 3); got != 0 {
		name, props, _ := registry.BlockStateName(got)
		t.Errorf("the activator rail above the removed support = %s%v, want air", name, props)
	}
}

func TestPlacingARailJoinsItsNeighbours(t *testing.T) {
	t.Parallel()
	type rail struct {
		x, y, z int32
		block   string
		shape   string
	}
	for _, tc := range []struct {
		name  string
		stand []rail
		want  []rail
	}{
		{"ascends under a raised rail",
			[]rail{{3, 64, 3, "minecraft:stone", ""}, {3, 65, 3, "minecraft:rail", ""}},
			[]rail{{2, 64, 3, "minecraft:rail", "ascending_east"}, {3, 65, 3, "minecraft:rail", "east_west"}}},
		{"curves between two rails",
			[]rail{{3, 64, 3, "minecraft:rail", ""}, {2, 64, 4, "minecraft:rail", ""}},
			[]rail{{2, 64, 3, "minecraft:rail", "south_east"}, {3, 64, 3, "minecraft:rail", "east_west"}, {2, 64, 4, "minecraft:rail", "north_south"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Builder")
			railPlayer(t, srv, c, "minecraft:rail", 1)
			for _, r := range tc.stand {
				if !srv.SetBlock(r.x, r.y, r.z, servertest.MustState(t, r.block, nil)) {
					t.Fatal("the standing blocks' chunk is not loaded")
				}
			}
			c.PlaceBlock(2, 63, 3, protocol.FaceTop)
			c.ExpectBlockAck()

			for _, r := range tc.want {
				servertest.ExpectBlockNamed(t, srv, r.x, r.y, r.z, r.block, map[string]string{"shape": r.shape})
			}
		})
	}
}
