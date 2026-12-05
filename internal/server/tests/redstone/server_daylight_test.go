package redstone

import (
	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/server"
)

func detectorPower(t *testing.T, srv *server.Server, x, y, z int32) int {
	t.Helper()
	name, props := servertest.StateProps(srv.BlockAt(x, y, z))
	if name != "minecraft:daylight_detector" {
		return -1
	}
	power, err := strconv.Atoi(props["power"])
	if err != nil {
		return -1
	}
	return power
}

func TestDaylightDetectorReadsNoonAndMidnight(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 6, 64, 6, "daylight_detector")
	servertest.Setblock(t, c, 7, 64, 6, "redstone_lamp")

	srv.SetDayTime(6000)
	servertest.WaitForTicks(t, srv, 40, func() bool { return detectorPower(t, srv, 6, 64, 6) == 15 },
		"the detector never read power 15 at noon")
	servertest.WaitForTicks(t, srv, 1, func() bool {
		_, lamp := servertest.StateProps(srv.BlockAt(7, 64, 6))
		return lamp["lit"] == "true"
	}, "the lamp beside the noon detector never lit")

	srv.SetDayTime(18000)
	servertest.WaitForTicks(t, srv, 40, func() bool { return detectorPower(t, srv, 6, 64, 6) == 0 },
		"the detector never read power 0 at midnight")
	servertest.WaitForTicks(t, srv, 10, func() bool {
		_, lamp := servertest.StateProps(srv.BlockAt(7, 64, 6))
		return lamp["lit"] == "false"
	}, "the lamp beside the dark detector never went out")
}

func TestDaylightDetectorFlipsInvertedOnUse(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 6, 64, 6, "daylight_detector")
	srv.SetDayTime(6000)
	servertest.WaitForTicks(t, srv, 40, func() bool { return detectorPower(t, srv, 6, 64, 6) == 15 },
		"the detector never read power 15 at noon")

	c.MoveToGround(5.5, 64, 7.5, true)
	c.Settle()
	c.UseBlock(6, 64, 6)
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 6, 64, 6, "minecraft:daylight_detector",
		map[string]string{"inverted": "true", "power": "0"})

	c.UseBlock(6, 64, 6)
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 6, 64, 6, "minecraft:daylight_detector",
		map[string]string{"inverted": "false", "power": "15"})
}
