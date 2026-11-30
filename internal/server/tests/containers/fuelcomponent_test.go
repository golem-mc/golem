package containers

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// openPlaced places the block from the first hotbar slot at (4,64,0) and opens it.
func openPlaced(t *testing.T, srv interface{ TickSurvival() }, w *servertest.WindowedClient, block string, menu int32) {
	t.Helper()
	w.SetCreativeSlot(36, servertest.ItemStack(t, block, 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.SettleKeeping()
	srv.TickSurvival()
	w.ExpectBlockAck()
	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpen(menu, true, 4, 64, 0)
}

// TestOwnCookingFuelBurnsEightSmelts: a stick carrying cooking_fuel with a
// burn time of 1600 cooks eight raw iron from one stick. vanilla:
// AbstractFurnaceBlockEntity.getBurnDuration
func TestOwnCookingFuelBurnsEightSmelts(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())
	servertest.StopTheLoop(t, srv)
	openPlaced(t, srv, w, "minecraft:furnace", protocol.MenuFurnace)

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:raw_iron", 8))
	w.Click(30, 0, protocol.ClickModeQuickMove)
	w.ExpectClickResult(map[int16]protocol.ItemStack{0: servertest.ItemStack(t, "minecraft:raw_iron", 8), 30: {}}, protocol.ItemStack{})
	stick := servertest.ItemStack(t, "minecraft:stick", 1)
	stick.SetCookingFuel(protocol.FuelComponent{Count: 1600, Speed: 1})
	w.SetCreativeSlot(37, stick)
	w.Click(31, 0, protocol.ClickModeQuickMove)
	w.ExpectClickResult(map[int16]protocol.ItemStack{1: stick, 31: {}}, protocol.ItemStack{})
	w.CloseWindow()
	w.ExpectWindowZero()

	runTheSmelts(t, srv, 8*200+2)
	got := srv.InventoryAt(4, 64, 0)
	want := servertest.ItemStack(t, "minecraft:iron_ingot", 8)
	if len(got) != 3 || !got[0].Empty() || !got[1].Empty() || !got[2].Equal(want) {
		t.Errorf("the furnace = %+v, want eight ingots from one stick", got)
	}
}

// vanilla: AbstractFurnaceBlockEntity.consumeFuel
func TestFurnaceFuelRemainder(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, "Tester", servertest.OpsListing(t, "Tester"))
	servertest.HoldTicks(t, srv)

	bucket := servertest.ItemStack(t, "minecraft:bucket", 1)
	glassBottle := servertest.ItemStack(t, "minecraft:glass_bottle", 1)
	lavaBucket := servertest.ItemStack(t, "minecraft:lava_bucket", 1)
	lavaBucket.SetMaxStackSize(16)
	// Run the case that spills last so each case starts with no item entities.
	for x, tc := range []struct {
		name, fuel string
		wantSlot   protocol.ItemStack
		drops      bool
	}{
		{"single lava bucket", "lava_bucket", bucket, false},
		{"honey bottle fuel", "honey_bottle[cooking_fuel={burn_time:200,speed_multiplier:1.0f}]", glassBottle, false},
		{"stacked lava buckets", "lava_bucket[max_stack_size=16] 2", lavaBucket, true},
	} {
		c.Run(t, tc.name, func(t *testing.T) {
			servertest.Setblock(t, c, int32(x), -60, 3, "furnace")
			replace := fmt.Sprintf("item replace block %d -60 3 container.", x)
			c.ChatCommand(replace + "0 with raw_iron")
			c.ChatCommand(replace + "1 with " + tc.fuel)
			c.Settle()

			servertest.RunTicks(t, srv, 1)

			slots := srv.InventoryAt(int32(x), -60, 3)
			if len(slots) != 3 {
				t.Fatalf("furnace has %d slots, want 3", len(slots))
			}
			if !slots[1].Equal(tc.wantSlot) {
				t.Errorf("fuel slot = %+v, want %+v", slots[1], tc.wantSlot)
			}
			if tc.drops {
				drop := servertest.ExpectOneDroppedItem(t, srv, "minecraft:bucket")
				if !drop.Stack.Equal(bucket) {
					t.Errorf("dropped stack = %+v, want %+v", drop.Stack, bucket)
				}
			} else {
				servertest.ExpectNoDroppedItems(t, srv)
			}
		})
	}
}
