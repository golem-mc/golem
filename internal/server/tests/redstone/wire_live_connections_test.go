package redstone

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestWirePowersByLiveConnections(t *testing.T) {
	t.Parallel()
	type put struct {
		x, y, z int32
		block   string
	}
	for _, tc := range []struct {
		name  string
		setup []put
		src   put
		check put
		name_ string
		props map[string]string
	}{
		{"dot lamp block", []put{{5, 64, 5, "redstone_wire"}, {4, 64, 5, "redstone_lamp"}}, put{6, 64, 5, "redstone_block"}, put{4, 64, 5, ""}, "minecraft:redstone_lamp", map[string]string{"lit": "true"}},
		{"dot lamp lever", []put{{5, 64, 5, "redstone_wire"}, {4, 64, 5, "redstone_lamp"}}, put{6, 64, 5, "lever[face=floor,powered=true]"}, put{4, 64, 5, ""}, "minecraft:redstone_lamp", map[string]string{"lit": "true"}},
		{"dot piston torch", []put{{5, 64, 5, "redstone_wire"}, {5, 64, 4, "piston[facing=north]"}}, put{5, 64, 6, "redstone_torch"}, put{5, 64, 4, ""}, "minecraft:piston", map[string]string{"extended": "true"}},
		{"lone cross lamp", []put{{5, 64, 5, "redstone_wire[north=side,south=side,east=side,west=side]"}, {5, 64, 4, "redstone_lamp"}}, put{6, 64, 5, "redstone_block"}, put{5, 64, 4, ""}, "minecraft:redstone_lamp", map[string]string{"lit": "false"}},
		{"quasi dot on glass", []put{{5, 63, 5, "glass"}, {5, 64, 5, "redstone_wire"}, {4, 63, 5, "piston[facing=up]"}}, put{6, 64, 5, "redstone_block"}, put{4, 63, 5, ""}, "minecraft:piston", map[string]string{"extended": "true"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.AttachActor(t)
			servertest.HoldTicks(t, srv)
			for _, p := range tc.setup {
				servertest.Setblock(t, c, p.x, p.y, p.z, p.block)
			}
			servertest.RunTicks(t, srv, 2)
			servertest.Setblock(t, c, tc.src.x, tc.src.y, tc.src.z, tc.src.block)
			servertest.RunTicks(t, srv, 3)
			servertest.ExpectBlockNamed(t, srv, tc.check.x, tc.check.y, tc.check.z, tc.name_, tc.props)
		})
	}
}
