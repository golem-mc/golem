package redstone

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func sensorScene(t *testing.T) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := servertest.AttachActor(t)
	standAtScene(c)
	srv.SetBlock(4, 64, 4, servertest.MustState(t, "minecraft:sculk_sensor", nil))
	servertest.HoldTicks(t, srv)
	return srv, c
}

func standAtScene(c *servertest.Client) {
	c.T.Helper()
	c.MoveToGround(0.5, 64, 4.5, true)
	c.Settle()
}

func expectSensor(t *testing.T, srv *server.Server, x, y, z int32, phase, power string) {
	t.Helper()
	servertest.ExpectBlockNamed(t, srv, x, y, z, "minecraft:sculk_sensor",
		map[string]string{"sculk_sensor_phase": phase, "power": power})
}

func placeStoneAt(c *servertest.Client, x int32) {
	c.T.Helper()
	servertest.PlaceFrom(c, "minecraft:stone", 0, 4, -90, x, 63, 4, protocol.FaceTop)
	c.Settle()
}

func TestAPlacedBlockActivatesASculkSensor(t *testing.T) {
	t.Parallel()
	srv, c := sensorScene(t)
	lamp := servertest.MustState(t, "minecraft:redstone_lamp", nil)
	srv.SetBlock(5, 64, 4, lamp)
	srv.SetBlock(5, 63, 4, lamp)

	placeStoneAt(c, 2)
	servertest.RunTicks(t, srv, 1)
	expectSensor(t, srv, 4, 64, 4, "inactive", "0")
	servertest.RunTicks(t, srv, 1)
	expectSensor(t, srv, 4, 64, 4, "active", "12")
	if !servertest.LampLitAt(srv, 5, 64, 4) {
		t.Error("the lamp beside the active sensor is not lit")
	}
	if !servertest.LampLitAt(srv, 5, 63, 4) {
		t.Error("the lamp beside the block under the active sensor is not lit")
	}

	servertest.RunTicks(t, srv, 29)
	expectSensor(t, srv, 4, 64, 4, "active", "12")
	servertest.RunTicks(t, srv, 1)
	expectSensor(t, srv, 4, 64, 4, "cooldown", "0")
	servertest.RunTicks(t, srv, 9)
	expectSensor(t, srv, 4, 64, 4, "cooldown", "0")
	servertest.RunTicks(t, srv, 1)
	expectSensor(t, srv, 4, 64, 4, "inactive", "0")
	if servertest.LampLitAt(srv, 5, 64, 4) || servertest.LampLitAt(srv, 5, 63, 4) {
		t.Error("a lamp stayed lit after the sensor went quiet")
	}
}

func TestSculkSensorPowerFallsWithDistance(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	standAtScene(c)
	sensor := servertest.MustState(t, "minecraft:sculk_sensor", nil)
	srv.SetBlock(-5, 64, 4, sensor)
	srv.SetBlock(11, 64, 4, sensor)
	servertest.HoldTicks(t, srv)

	placeStoneAt(c, 2)
	servertest.RunTicks(t, srv, 6)
	expectSensor(t, srv, -5, 64, 4, "inactive", "0")
	servertest.RunTicks(t, srv, 1)
	expectSensor(t, srv, -5, 64, 4, "active", "2")
	servertest.RunTicks(t, srv, 5)
	expectSensor(t, srv, 11, 64, 4, "inactive", "0")
}

func TestASculkSensorsComparatorReadsTheFrequency(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	servertest.LayComparatorScene(t, c, srv, 5, 64, 4)
	srv.SetBlock(4, 64, 4, servertest.MustState(t, "minecraft:sculk_sensor", nil))
	servertest.HoldTicks(t, srv)

	placeStoneAt(c, 2)
	servertest.RunTicks(t, srv, 6)
	expectSensor(t, srv, 4, 64, 4, "active", "12")
	if got := servertest.WirePowerAt(srv, 6, 64, 4); got != "13" {
		t.Fatalf("the comparator gives %q for a placed block, want 13", got)
	}

	servertest.RunTicks(t, srv, 40)
	expectSensor(t, srv, 4, 64, 4, "inactive", "0")
	c.BreakBlock(2, 64, 4)
	c.Settle()
	servertest.RunTicks(t, srv, 6)
	expectSensor(t, srv, 4, 64, 4, "active", "12")
	if got := servertest.WirePowerAt(srv, 6, 64, 4); got != "12" {
		t.Fatalf("the comparator gives %q for a broken block, want 12", got)
	}
}

func TestALandingActivatesASculkSensor(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Lander")
	srv.SetBlock(3, 64, 0, servertest.MustState(t, "minecraft:sculk_sensor", nil))
	servertest.HoldTicks(t, srv)

	c.FallSix(0.5)
	servertest.RunTicks(t, srv, 3)
	expectSensor(t, srv, 3, 64, 0, "active", "10")
}
