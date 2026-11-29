package containers

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// TestADispenserBehaviourPostsItsGameEvent runs each behaviour beside a sculk
// sensor and reads the frequency of the last vibration it heard.
// vanilla: DispenseItemBehavior (a water bottle on a convertible_to_mud block
// posts fluid_place; a glass bottle has no mud path), BucketItem.playEmptySound, BlockItem.place
func TestADispenserBehaviourPostsItsGameEvent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		item   string
		target string // block standing in the target cell, if any
		want   int32
	}{
		{"minecraft:water_bucket", "", 13},
		{"minecraft:bucket", "minecraft:water", 12},
		{"minecraft:flint_and_steel", "", 13},
		{"minecraft:pig_spawn_egg", "", 14},
		{"minecraft:tnt", "", 14},
		{"minecraft:shulker_box", "", 13},
		{"minecraft:axolotl_bucket", "", 14},
		{"minecraft:powder_snow_bucket", "", 13},
		{"minecraft:glass_bottle", "minecraft:water", 12},
		{"minecraft:glass_bottle", "minecraft:bee_nest", 12},
		{"minecraft:potion", "minecraft:dirt", 13},
	} {
		t.Run(tc.item, func(t *testing.T) {
			t.Parallel()
			srv, w := servertest.Dispensing(t)
			stack := servertest.ItemStack(t, tc.item, 1)
			if tc.item == "minecraft:potion" {
				stack = servertest.PotionBottle(t, tc.item, "minecraft:water")
			}
			if !srv.SetInventoryAt(4, 64, 0, 0, stack) {
				t.Fatal("the dispenser has no block entity to fill")
			}
			w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:redstone_block", 1))
			w.Sneak(true)
			w.PlaceBlock(4, 64, 0, protocol.FaceTop)
			w.Sneak(false)
			w.SettleKeeping()
			srv.TickSurvival()
			w.ExpectBlockAck()
			// The sensor stands after the player's own placement, so only the
			// dispense is left to be heard.
			if tc.target != "" {
				srv.SetBlock(4, 64, 1, servertest.MustState(t, tc.target, targetProps(tc.target)))
			}
			srv.SetBlock(7, 64, 0, registry.BlockStates["minecraft:sculk_sensor"])
			srv.TickPhysics(8)
			servertest.HoldTicks(t, srv)
			waitSensorHeard(t, srv, 7, 64, 0, "the sensor to hear the dispenser")
			if got := sensorFrequency(t, srv, 7, 64, 0); got != tc.want {
				t.Errorf("%s gave frequency %d, want %d", tc.item, got, tc.want)
			}
		})
	}
}

// targetProps are the properties of the block standing in the target cell.
func targetProps(name string) map[string]string {
	if name == "minecraft:bee_nest" {
		return map[string]string{"facing": "north", "honey_level": "5"}
	}
	return map[string]string{"level": "0"}
}
