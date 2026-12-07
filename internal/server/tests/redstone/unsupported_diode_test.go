package redstone

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestUnsupportedDiodeBreaksOnNeighborUpdate(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, diode, trigger string
		dx, dz               int32
		breaks               bool
	}{
		{"torch", "repeater", "redstone_torch", 0, 1, true},
		{"repeater", "repeater", "repeater[facing=east]", 1, 0, true},
		{"comparator", "repeater", "comparator[facing=east]", 1, 0, true},
		{"wire", "repeater", "redstone_wire", 0, -1, true},
		{"comparator floating", "comparator", "repeater[facing=east]", 1, 0, true},
		{"supported", "repeater", "repeater[facing=east]", 1, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.AttachActor(t)
			servertest.HoldTicks(t, srv)
			const x, y, z = 5, 70, 5
			ty := int32(y)
			if tc.breaks {
				ty--
			} else {
				servertest.Setblock(t, c, x, y-1, z, "stone")
			}
			servertest.Setblock(t, c, x+tc.dx, ty-1, z+tc.dz, "stone")
			servertest.Setblock(t, c, x, y, z, tc.diode+"[facing=east]")
			servertest.Setblock(t, c, x+tc.dx, ty, z+tc.dz, tc.trigger)
			servertest.RunTicks(t, srv, 2)
			if tc.breaks {
				servertest.ExpectBlockNamed(t, srv, x, y, z, "minecraft:air", nil)
				servertest.ExpectOneDroppedItem(t, srv, "minecraft:"+tc.diode)
			} else {
				servertest.ExpectBlockNamed(t, srv, x, y, z, "minecraft:"+tc.diode, nil)
			}
		})
	}
}
