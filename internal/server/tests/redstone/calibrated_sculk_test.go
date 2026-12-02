package redstone

// The calibrated sculk sensor: a sixteen-block range, ten active ticks, a
// frequency filter read off the powered back face, and no signal out of it.
// vanilla: CalibratedSculkSensorBlock, CalibratedSculkSensorBlockEntity

import (
	"sync/atomic"
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

// calibratedAt stands a calibrated sensor facing north at (x, 64, 4).
func calibratedAt(t *testing.T, srv *server.Server, x int32) {
	t.Helper()
	srv.SetBlock(x, 64, 4, servertest.MustState(t, "minecraft:calibrated_sculk_sensor",
		map[string]string{"facing": "north"}))
}

func expectCalibrated(t *testing.T, srv *server.Server, x int32, phase, power string) {
	t.Helper()
	servertest.ExpectBlockNamed(t, srv, x, 64, 4, "minecraft:calibrated_sculk_sensor",
		map[string]string{"sculk_sensor_phase": phase, "power": power, "facing": "north"})
}

// TestACalibratedSculkSensorHearsSixteenBlocksForTenTicks places stone twelve
// blocks from a calibrated sensor and from a plain one: only the calibrated
// one hears it, with power 4, and goes quiet after ten active ticks.
// vanilla: CalibratedSculkSensorBlockEntity.VibrationUser.getListenerRadius,
// CalibratedSculkSensorBlock.getActiveTicks
func TestACalibratedSculkSensorHearsSixteenBlocksForTenTicks(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	calibratedAt(t, srv, 14)
	srv.SetBlock(14, 64, 6, servertest.MustState(t, "minecraft:sculk_sensor", nil))
	servertest.HoldTicks(t, srv)

	placeStoneAt(c, 2)
	servertest.RunTicks(t, srv, 11)
	expectCalibrated(t, srv, 14, "inactive", "0")
	servertest.RunTicks(t, srv, 1)
	// 15 - floor(15/16 * 12)
	expectCalibrated(t, srv, 14, "active", "4")
	servertest.ExpectBlockNamed(t, srv, 14, 64, 6, "minecraft:sculk_sensor",
		map[string]string{"sculk_sensor_phase": "inactive", "power": "0"})
	servertest.RunTicks(t, srv, 9)
	expectCalibrated(t, srv, 14, "active", "4")
	servertest.RunTicks(t, srv, 1)
	expectCalibrated(t, srv, 14, "cooldown", "0")
	servertest.RunTicks(t, srv, 10)
	expectCalibrated(t, srv, 14, "inactive", "0")
}

// TestACalibratedSculkSensorFiltersByItsBackSignal powers the back of the
// sensor with 13, the frequency of a placed block: a placed block is heard, a
// broken one (12) is not.
// vanilla: CalibratedSculkSensorBlockEntity.VibrationUser.canReceiveVibration
func TestACalibratedSculkSensorFiltersByItsBackSignal(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	calibratedAt(t, srv, 4)
	srv.SetBlock(4, 64, 5, servertest.MustState(t, "minecraft:target", map[string]string{"power": "13"}))
	servertest.HoldTicks(t, srv)

	c.BreakBlock(1, 63, 4)
	c.Settle()
	servertest.RunTicks(t, srv, 8)
	expectCalibrated(t, srv, 4, "inactive", "0")
	// Unfiltered, the same break is heard.
	srv.SetBlock(4, 64, 5, servertest.MustState(t, "minecraft:air", nil))
	c.BreakBlock(3, 63, 4)
	c.Settle()
	servertest.RunTicks(t, srv, 8)
	expectCalibrated(t, srv, 4, "active", "14")
	servertest.RunTicks(t, srv, 40)
	srv.SetBlock(4, 64, 5, servertest.MustState(t, "minecraft:target", map[string]string{"power": "13"}))

	placeStoneAt(c, 2)
	servertest.RunTicks(t, srv, 6)
	expectCalibrated(t, srv, 4, "active", "14")
}

// vanilla: ShelfBlock.neighborChanged, VibrationSystem.VIBRATION_FREQUENCY_FOR_EVENT
func TestAShelfPowerEdgeActivatesACalibratedSculkSensor(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	servertest.HoldTicks(t, srv)
	servertest.LayComparatorScene(t, c, srv, 1, 64, 4)
	calibratedAt(t, srv, 0)
	// The shelf is at the listener's range limit, the power source beyond it.
	servertest.Setblock(t, c, 16, 64, 4, "oak_shelf[facing=north]")
	expectCalibrated(t, srv, 0, "inactive", "0")

	servertest.Setblock(t, c, 17, 64, 4, "redstone_block")
	servertest.ExpectBlockNamed(t, srv, 16, 64, 4, "minecraft:oak_shelf", map[string]string{"powered": "true"})
	servertest.RunTicks(t, srv, 19)
	expectCalibrated(t, srv, 0, "active", "1")
	if got := servertest.WirePowerAt(srv, 2, 64, 4); got != "10" {
		t.Errorf("the comparator gives %q when the shelf powers up, want 10", got)
	}

	servertest.RunTicks(t, srv, 20)
	expectCalibrated(t, srv, 0, "inactive", "0")
	servertest.Setblock(t, c, 17, 64, 4, "air")
	servertest.ExpectBlockNamed(t, srv, 16, 64, 4, "minecraft:oak_shelf", map[string]string{"powered": "false"})
	servertest.RunTicks(t, srv, 19)
	expectCalibrated(t, srv, 0, "active", "1")
	if got := servertest.WirePowerAt(srv, 2, 64, 4); got != "9" {
		t.Errorf("the comparator gives %q when the shelf powers down, want 9", got)
	}
}

// vanilla: LivingEntity.onEquipItem, VibrationSystem.VIBRATION_FREQUENCY_FOR_EVENT
func TestSaddlingHorsePostsEquip(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	servertest.HoldTicks(t, srv)
	servertest.Setblock(t, c, 4, 64, 5, "comparator[facing=south]")
	servertest.Setblock(t, c, 4, 64, 6, "composter[level=5]")
	servertest.RunTicks(t, srv, 2)
	comparator, _ := srv.BlockEntityTagAt(4, 64, 5)
	if got, _ := nbt.IntField(comparator, "OutputSignal"); got != 5 {
		t.Fatalf("comparator output = %d, want 5", got)
	}
	servertest.Setblock(t, c, 4, 64, 4, "calibrated_sculk_sensor[facing=north]")
	c.MoveToGround(2.5, 64, 9.5, true)
	const horseX, horseY, horseZ = 4.5, 64, 9.5
	id := srv.SpawnMob("minecraft:horse", horseX, horseY, horseZ)
	if !srv.SetMobNoAI(id) {
		t.Fatal("the horse did not spawn")
	}
	srv.TameHorse(id)
	saddle := servertest.ItemStack(t, "minecraft:saddle", 1)
	c.SetCreativeSlot(player.HotbarSlot, saddle)
	c.Settle()
	servertest.RunTicks(t, srv, 20)

	var equipEvents atomic.Int32
	srv.ObserveGameEvents(func(event string, x, y, z float64) {
		if event == "minecraft:equip" && x == horseX && y == horseY && z == horseZ {
			equipEvents.Add(1)
		}
	})
	c.UseOn(id)
	c.Settle()
	servertest.RunTicks(t, srv, 20)

	if got := srv.MobEquipment(id, "saddle"); got.ItemID != saddle.ItemID || got.Count != 1 {
		t.Fatalf("equipped saddle = %v, want one saddle", got)
	}
	tag, ok := srv.BlockEntityTagAt(4, 64, 4)
	if !ok {
		t.Fatal("the sensor has no block entity")
	}
	if got, _ := nbt.IntField(tag, "last_vibration_frequency"); got != 5 {
		t.Errorf("the sensor heard frequency %d, want 5", got)
	}
	if got := equipEvents.Load(); got != 1 {
		t.Errorf("posted %d equip events at the horse, want 1", got)
	}
}
