package redstone

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestComparatorReadsStateBasedAnalogOutputs(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	servertest.LayComparatorScene(t, c, srv, 5, 64, 0)

	for _, tc := range []struct{ block, want string }{
		{"minecraft:composter[level=4]", "4"},
		{"minecraft:cake[bites=2]", "10"},
		{"minecraft:water_cauldron[level=2]", "2"},
		{"minecraft:lectern[facing=north,has_book=true,powered=false]", "14"},
		{"minecraft:end_portal_frame[eye=true,facing=north]", "15"},
		{"minecraft:white_candle_cake[lit=true]", "14"},
		{"minecraft:white_candle_cake[lit=false]", "14"},
		{"minecraft:beehive[facing=north,honey_level=3]", "3"},
		{"minecraft:bee_nest[facing=north,honey_level=5]", "5"},
		{"minecraft:respawn_anchor[charges=3]", "11"},
		{"minecraft:sculk_sensor[power=10,sculk_sensor_phase=inactive,waterlogged=false]", "0"},
		{"minecraft:calibrated_sculk_sensor[power=10,sculk_sensor_phase=active,waterlogged=false]", "0"},
		{"minecraft:copper_bulb[lit=true,powered=false]", "15"},
	} {
		servertest.Setblock(t, c, 4, 64, 0, tc.block)
		c.Settle()
		servertest.ExpectWirePower(t, srv, 6, 64, 0, tc.want)
	}
}

func TestAComposterChangeReachesItsComparator(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	servertest.LayComparatorScene(t, c, srv, 5, 64, 0)
	servertest.Setblock(t, c, 4, 64, 0, "minecraft:composter[level=0]")
	c.Settle()
	servertest.ExpectWirePower(t, srv, 6, 64, 0, "0")

	c.SetCreativeSlot(player.HotbarSlot, servertest.ItemStack(t, "minecraft:pumpkin_pie", 1))
	c.UseBlock(4, 64, 0)
	c.Settle()
	servertest.ExpectWirePower(t, srv, 6, 64, 0, "1")
}

func TestAComposterChangeWakesThroughAConductor(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	servertest.LayComparatorScene(t, c, srv, 5, 64, 0)
	servertest.Setblock(t, c, 4, 64, 0, "minecraft:stone")
	servertest.Setblock(t, c, 3, 64, 0, "minecraft:composter[level=4]")
	c.Settle()
	servertest.ExpectWirePower(t, srv, 6, 64, 0, "4")

	servertest.Setblock(t, c, 3, 64, 0, "minecraft:composter[level=6]")
	c.Settle()
	servertest.ExpectWirePower(t, srv, 6, 64, 0, "6")
}
