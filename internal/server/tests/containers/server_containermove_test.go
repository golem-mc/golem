package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"strconv"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func placeAHopperOnTheGround(t *testing.T, srv *server.Server, w *servertest.WindowedClient, x, y, z int32) {
	t.Helper()
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:hopper", 1))
	w.PlaceBlock(x, y-1, z, protocol.FaceTop)
	w.ExpectBlockAck()
	if name, props := servertest.StatePropsOf(t, srv, x, y, z); name != "minecraft:hopper" || props["facing"] != "down" {
		t.Fatalf("the hopper stands as %s %v, want a hopper facing down", name, props)
	}
}

func digAChestUnder(t *testing.T, srv *server.Server, w *servertest.WindowedClient, x, y, z int32) {
	t.Helper()
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:stone_pickaxe", 1))
	w.BreakBlock(x, y, z)
	w.ExpectBlockAck()
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:chest", 1))
	w.Sneak(true)
	w.PlaceBlock(x, y+1, z, protocol.FaceBottom)
	w.Sneak(false)
	w.SettleKeeping()
	srv.TickSurvival()
	w.ExpectBlockAck()
	if name, _ := servertest.StatePropsOf(t, srv, x, y, z); name != "minecraft:chest" {
		t.Fatalf("the chest stands as %s, want a chest under the hopper", name)
	}
}

func TestAHopperFeedsTheContainerBelowIt(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	placeAHopperOnTheGround(t, srv, w, 4, 64, 0)
	digAChestUnder(t, srv, w, 4, 63, 0)
	srv.StopTick()

	if !srv.SetInventoryAt(4, 64, 0, 0, servertest.ItemStack(t, "minecraft:dirt", 2)) {
		t.Fatal("the hopper has no block entity to fill")
	}

	servertest.TickBlockEntitiesByHand(srv, 1)
	if got := srv.InventoryAt(4, 63, 0); servertest.NothingIn(got) || got[0].Count != 1 {
		t.Errorf("the chest below holds %+v, want one dirt in slot 0", got)
	}
	if got := srv.InventoryAt(4, 64, 0); servertest.NothingIn(got) || got[0].Count != 1 {
		t.Errorf("the hopper holds %+v, want one dirt left in slot 0", got)
	}
	if got := srv.HopperCooldownAt(4, 64, 0); got != 8 {
		t.Errorf("the hopper's cooldown after a move is %d, want 8", got)
	}

	servertest.TickBlockEntitiesByHand(srv, 7)
	if got := srv.InventoryAt(4, 63, 0); servertest.NothingIn(got) || got[0].Count != 1 {
		t.Errorf("the chest below holds %+v after the quiet, want still one dirt", got)
	}

	servertest.TickBlockEntitiesByHand(srv, 1)
	if got := srv.InventoryAt(4, 63, 0); servertest.NothingIn(got) || got[0].Count != 2 {
		t.Errorf("the chest below holds %+v, want both dirt", got)
	}
	if got := srv.InventoryAt(4, 64, 0); !servertest.NothingIn(got) {
		t.Errorf("the hopper holds %+v, want it empty", got)
	}
}

func TestAHopperDrainsTheContainerAboveIt(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	placeAHopperOnTheGround(t, srv, w, 4, 64, 0)
	digAChestUnder(t, srv, w, 4, 63, 0)

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:chest", 1))
	w.Sneak(true)
	w.PlaceBlock(4, 64, 0, protocol.FaceTop)
	w.Sneak(false)
	w.SettleKeeping()
	srv.TickSurvival()
	w.ExpectBlockAck()
	srv.StopTick()

	if !srv.SetInventoryAt(4, 65, 0, 0, servertest.ItemStack(t, "minecraft:dirt", 1)) {
		t.Fatal("the chest above has no block entity to fill")
	}
	if !srv.SetInventoryAt(4, 65, 0, 1, servertest.ItemStack(t, "minecraft:stick", 1)) {
		t.Fatal("the chest above has no second slot to fill")
	}
	if !srv.SetInventoryAt(4, 65, 0, 2, servertest.ItemStack(t, "minecraft:cobblestone", 1)) {
		t.Fatal("the chest above has no third slot to fill")
	}

	servertest.TickBlockEntitiesByHand(srv, 1)
	hopper := srv.InventoryAt(4, 64, 0)
	if servertest.NothingIn(hopper) || hopper[0].Count != 1 || hopper[0].ItemID != servertest.ItemStack(t, "minecraft:dirt", 1).ItemID || !hopper[1].Empty() {
		t.Errorf("the hopper holds %+v, want one dirt taken in and nothing beside it", hopper)
	}
	if got := srv.InventoryAt(4, 65, 0); len(got) < 3 || !got[0].Empty() || got[1].Empty() || got[2].Empty() {
		t.Errorf("the chest above holds %+v, want the dirt gone and the other two kept", got)
	}
	if got := srv.HopperCooldownAt(4, 64, 0); got != 8 {
		t.Errorf("the hopper's cooldown after the suck is %d, want 8", got)
	}

	servertest.TickBlockEntitiesByHand(srv, 7)
	if got := srv.InventoryAt(4, 64, 0); servertest.NothingIn(got) || got[0].Count != 1 || !got[1].Empty() {
		t.Errorf("the hopper holds %+v after the quiet, want the one dirt alone", got)
	}

	servertest.TickBlockEntitiesByHand(srv, 1)
	if got := srv.InventoryAt(4, 65, 0); len(got) < 3 || !got[0].Empty() || !got[1].Empty() || got[2].Empty() {
		t.Errorf("the chest above holds %+v, want the stick gone and the cobblestone kept", got)
	}
	hopper = srv.InventoryAt(4, 64, 0)
	if servertest.NothingIn(hopper) || hopper[0].Count != 1 || hopper[0].ItemID != servertest.ItemStack(t, "minecraft:stick", 1).ItemID || !hopper[1].Empty() {
		t.Errorf("the hopper holds %+v, want the one stick taken in", hopper)
	}
	if got := srv.InventoryAt(4, 63, 0); servertest.NothingIn(got) || got[0].Count != 1 {
		t.Errorf("the chest below holds %+v, want the dirt fed on", got)
	}
}

func TestAHopperChainRunsAtVanillasRate(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.OpenWindowed(t, servertest.BlockTestConfig())
	srv.StopTick()

	for _, c := range []struct {
		y    int32
		name string
	}{
		{66, "minecraft:chest"},
		{65, "minecraft:hopper"},
		{64, "minecraft:hopper"},
		{63, "minecraft:chest"},
	} {
		if !srv.PlaceContainer(4, c.y, 0, c.name) {
			t.Fatalf("could not place %s at y=%d", c.name, c.y)
		}
	}
	if !srv.SetInventoryAt(4, 66, 0, 0, servertest.ItemStack(t, "minecraft:dirt", 64)) {
		t.Fatal("the chest above has no block entity to fill")
	}
	if !srv.SetInventoryAt(4, 65, 0, 0, servertest.ItemStack(t, "minecraft:dirt", 10)) {
		t.Fatal("the top hopper has no block entity to fill")
	}

	count := func(y int32) int {
		n := 0
		for _, s := range srv.InventoryAt(4, y, 0) {
			n += int(s.Count)
		}
		return n
	}
	for tick := 1; tick <= 40; tick++ {
		srv.TickPhysics(1)
		srv.TickBlockEntities()

		if want := 10 - tick/8; count(65) != want {
			t.Fatalf("after %d ticks the top hopper holds %d, want %d", tick, count(65), want)
		}
		if want := 1 + (tick-1)/8; count(64) != want {
			t.Fatalf("after %d ticks the lower hopper holds %d, want %d", tick, count(64), want)
		}
		if want := tick / 8; count(63) != want {
			t.Fatalf("after %d ticks the chest below holds %d, want %d", tick, count(63), want)
		}
		if want := 64 - (tick+7)/8; count(66) != want {
			t.Fatalf("after %d ticks the chest above holds %d, want %d", tick, count(66), want)
		}
		if tick == 1 {
			if got := srv.HopperCooldownAt(4, 64, 0); got != 7 {
				t.Fatalf("the lower hopper's chained cooldown is %d, want 7", got)
			}
			if got := srv.HopperCooldownAt(4, 65, 0); got != 8 {
				t.Fatalf("the top hopper's cooldown after its move is %d, want 8", got)
			}
		}
	}
}

func TestAHopperStopsWhenPowered(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	placeAHopperOnTheGround(t, srv, w, 4, 64, 0)
	digAChestUnder(t, srv, w, 4, 63, 0)

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:redstone_block", 1))
	w.Sneak(true)
	w.PlaceBlock(4, 64, 0, protocol.FaceEast)
	w.Sneak(false)
	w.SettleKeeping()
	srv.TickSurvival()
	w.ExpectBlockAck()
	srv.StopTick()

	srv.TickPhysics(3)
	if !srv.SetInventoryAt(4, 64, 0, 0, servertest.ItemStack(t, "minecraft:dirt", 1)) {
		t.Fatal("the hopper has no block entity to fill")
	}

	servertest.TickBlockEntitiesByHand(srv, 3)
	if got := srv.InventoryAt(4, 63, 0); !servertest.NothingIn(got) {
		t.Errorf("the powered hopper fed the chest %+v, want nothing moved", got)
	}
	if got := srv.InventoryAt(4, 64, 0); servertest.NothingIn(got) || got[0].Count != 1 {
		t.Errorf("the powered hopper holds %+v, want its dirt kept", got)
	}

	w.BreakBlock(5, 64, 0)
	w.SettleKeeping()
	srv.TickSurvival()
	w.ExpectBlockAck()
	srv.TickPhysics(3)
	servertest.TickBlockEntitiesByHand(srv, 1)
	if got := srv.InventoryAt(4, 63, 0); servertest.NothingIn(got) || got[0].Count != 1 {
		t.Errorf("the freed hopper holds %+v below, want the dirt out", got)
	}
}

func TestADropperFeedsTheContainerItFaces(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	w.FacePlayer(4.5, 64, 1.5, 180, 0)
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:chest", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:dropper", 1))
	w.Sneak(true)
	w.PlaceBlock(4, 64, 0, protocol.FaceNorth)
	w.Sneak(false)
	w.SettleKeeping()
	srv.TickSurvival()
	w.ExpectBlockAck()
	if name, props := servertest.StatePropsOf(t, srv, 4, 64, -1); name != "minecraft:dropper" || props["facing"] != "south" {
		t.Fatalf("the dropper stands as %s %v, want one facing south into the chest", name, props)
	}

	srv.StopTick()
	if !srv.SetInventoryAt(4, 64, -1, 0, servertest.ItemStack(t, "minecraft:dirt", 3)) {
		t.Fatal("the dropper has no block entity to fill")
	}
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:redstone_block", 1))
	w.Sneak(true)
	w.PlaceBlock(4, 64, -1, protocol.FaceTop)
	w.Sneak(false)
	w.SettleKeeping()
	srv.TickSurvival()
	w.ExpectBlockAck()

	srv.TickPhysics(8)
	if got := srv.InventoryAt(4, 64, 0); servertest.NothingIn(got) || got[0].Count != 1 {
		t.Errorf("the chest holds %+v, want the dirt the dropper pushed", got)
	}
	if got := srv.InventoryAt(4, 64, -1); servertest.NothingIn(got) || got[0].Count != 2 {
		t.Errorf("the dropper holds %+v, want one dirt spent", got)
	}
}

func TestADispenserPoursAndScoopsItsBuckets(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	w.FacePlayer(2.5, 64, -1.5, 180, 0)
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:dispenser", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()

	srv.StopTick()
	if !srv.SetInventoryAt(4, 64, 0, 0, servertest.ItemStack(t, "minecraft:water_bucket", 1)) {
		t.Fatal("the dispenser has no block entity to fill")
	}
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:redstone_block", 1))
	w.Sneak(true)
	w.PlaceBlock(4, 64, 0, protocol.FaceTop)
	w.Sneak(false)
	w.SettleKeeping()
	srv.TickSurvival()
	w.ExpectBlockAck()

	srv.TickPhysics(8)
	if name, props := servertest.StatePropsOf(t, srv, 4, 64, 1); name != "minecraft:water" || props["level"] != "0" {
		t.Errorf("the pour left %s %v at the target, want a water source", name, props)
	}
	if got := srv.InventoryAt(4, 64, 0); servertest.NothingIn(got) || got[0].ItemID != servertest.ItemStack(t, "minecraft:bucket", 1).ItemID {
		t.Errorf("the dispenser holds %+v, want the bucket the pour left", got)
	}

	w.BreakBlock(4, 65, 0)
	w.SettleKeeping()
	srv.TickSurvival()
	w.ExpectBlockAck()
	srv.TickPhysics(8)
	srv.SetInventoryAt(4, 64, 0, 0, servertest.ItemStack(t, "minecraft:bucket", 1))
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:redstone_block", 1))
	w.Sneak(true)
	w.PlaceBlock(4, 64, 0, protocol.FaceTop)
	w.Sneak(false)
	w.SettleKeeping()
	srv.TickSurvival()
	w.ExpectBlockAck()
	srv.TickPhysics(8)
	if name, _ := servertest.StatePropsOf(t, srv, 4, 64, 1); name != "minecraft:air" {
		t.Errorf("the scoop left %s at the target, want the water taken", name)
	}
	if got := srv.InventoryAt(4, 64, 0); servertest.NothingIn(got) || got[0].ItemID != servertest.ItemStack(t, "minecraft:water_bucket", 1).ItemID {
		t.Errorf("the dispenser holds %+v, want the water bucket the scoop filled", got)
	}
}

func TestADispenserLaunchesItsProjectile(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		item  protocol.ItemStack
		check func(t *testing.T, srv *server.Server)
		left  int32
	}{
		{"arrow", servertest.ItemStack(t, "minecraft:arrow", 3), func(t *testing.T, srv *server.Server) {
			arrows := srv.ArrowsInDimension(world.DimensionName)
			if len(arrows) != 1 {
				t.Fatalf("the dispenser left %d arrows, want the one it shot", len(arrows))
			}
			if arrows[0].Z <= 2.0 {
				t.Errorf("the arrow stands at (%.3f, %.3f, %.3f), want it flown south of the face", arrows[0].X, arrows[0].Y, arrows[0].Z)
			}
		}, 2},
		{"tnt", servertest.ItemStack(t, "minecraft:tnt", 1), func(t *testing.T, srv *server.Server) {
			tnts := srv.TNTsInDimension(world.DimensionName)
			if len(tnts) != 1 {
				t.Fatalf("the dispenser left %d primed bodies, want the one it lit", len(tnts))
			}
			if tnts[0].Fuse >= 80 || tnts[0].Fuse < 70 {
				t.Errorf("the body burns with %d fuse, want the eighty the birth planted, spent down", tnts[0].Fuse)
			}
			if tnts[0].X < 4.3 || tnts[0].X > 4.7 || tnts[0].Z < 1.3 || tnts[0].Z > 1.7 {
				t.Errorf("the body stands at (%.3f, %.3f, %.3f), want it half a block along inside the target", tnts[0].X, tnts[0].Y, tnts[0].Z)
			}
		}, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

			w.FacePlayer(2.5, 64, 0.5, 180, 0)
			w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:dispenser", 1))
			w.PlaceBlock(4, 63, 0, protocol.FaceTop)
			w.ExpectBlockAck()

			srv.StopTick()
			if !srv.SetInventoryAt(4, 64, 0, 0, tc.item) {
				t.Fatal("the dispenser has no block entity to fill")
			}
			w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:redstone_block", 1))
			w.Sneak(true)
			w.PlaceBlock(4, 64, 0, protocol.FaceTop)
			w.Sneak(false)
			w.SettleKeeping()
			srv.TickSurvival()
			w.ExpectBlockAck()

			srv.TickPhysics(8)
			srv.TickEntities(8)
			tc.check(t, srv)
			got := srv.InventoryAt(4, 64, 0)
			if tc.left == 0 && !servertest.NothingIn(got) || tc.left != 0 && (servertest.NothingIn(got) || got[0].Count != tc.left) {
				t.Errorf("the dispenser holds %+v, want %d of its %s left", got, tc.left, tc.name)
			}
		})
	}
}

func TestADispenserGrowsWithItsBoneMeal(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	w.FacePlayer(2.5, 64, 0.5, 180, 0)
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:dispenser", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()

	young, ok := registry.FindState("minecraft:wheat", map[string]string{"age": "0"})
	if !ok {
		t.Fatal("the registry holds no wheat")
	}
	farmland, ok := registry.FindState("minecraft:farmland", map[string]string{"moisture": "7"})
	if !ok {
		t.Fatal("the registry holds no farmland")
	}
	srv.SetLoadedBlock(4, 63, 1, farmland)
	srv.SetLoadedBlock(4, 64, 1, young)

	srv.StopTick()
	if !srv.SetInventoryAt(4, 64, 0, 0, servertest.ItemStack(t, "minecraft:bone_meal", 1)) {
		t.Fatal("the dispenser has no block entity to fill")
	}
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:redstone_block", 1))
	w.Sneak(true)
	w.PlaceBlock(4, 64, 0, protocol.FaceTop)
	w.Sneak(false)
	w.SettleKeeping()
	srv.TickSurvival()
	w.ExpectBlockAck()

	srv.TickPhysics(8)
	_, props := servertest.StatePropsOf(t, srv, 4, 64, 1)
	age, err := strconv.Atoi(props["age"])
	if err != nil || age == 0 {
		t.Errorf("the wheat stands at age %q, want the draw to have ripened it", props["age"])
	}
	if got := srv.InventoryAt(4, 64, 0); !servertest.NothingIn(got) {
		t.Errorf("the dispenser holds %+v, want the bone meal spent", got)
	}

	w.BreakBlock(4, 64, 1)
	w.SettleKeeping()
	srv.TickSurvival()
	w.ExpectBlockAck()
	srv.SetInventoryAt(4, 64, 0, 0, servertest.ItemStack(t, "minecraft:bone_meal", 1))
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:redstone_block", 1))
	w.Sneak(true)
	w.PlaceBlock(4, 64, 0, protocol.FaceTop)
	w.Sneak(false)
	w.SettleKeeping()
	srv.TickSurvival()
	w.ExpectBlockAck()
	srv.TickPhysics(8)
	if got := srv.InventoryAt(4, 64, 0); servertest.NothingIn(got) || got[0].Count != 1 {
		t.Errorf("the dispenser holds %+v, want the bone meal kept where nothing grew", got)
	}
}

func watchTheTick(t *testing.T) (stop func()) {
	t.Helper()
	watchdog := time.AfterFunc(20*time.Second, func() {
		panic(t.Name() + ": the tick stopped inside the dispense visit")
	})
	return func() { watchdog.Stop() }
}

func TestBreakingAShulkerBoxDropsItWithWhatItHeld(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalConfig(), "Packrat", servertest.OpsListing(t, "Packrat"))

	const bx, by, bz = int32(2), int32(64), int32(2)
	box, ok := registry.ItemID("minecraft:shulker_box")
	if !ok {
		t.Fatal("the item registry has no shulker box")
	}
	srv.GiveSlot("Packrat", player.HotbarSlot, protocol.ItemStack{ItemID: box, Count: 1})
	c.MoveStep(0.5, 64, 0.5, true)
	c.PlaceBlock(bx, by-1, bz, protocol.FaceTop)
	if seq := c.ExpectBlockAck(); seq != 1 {
		t.Errorf("acknowledged sequence = %d, want 1", seq)
	}
	c.SettleAndCollect(func(int32, []byte) {})
	if name, _ := servertest.StatePropsOf(t, srv, bx, by, bz); name != "minecraft:shulker_box" {
		t.Fatalf("the box stands as %s, want a shulker box", name)
	}

	dirt, ok := registry.ItemID("minecraft:dirt")
	if !ok {
		t.Fatal("the item registry has no dirt")
	}
	stick, ok := registry.ItemID("minecraft:stick")
	if !ok {
		t.Fatal("the item registry has no stick")
	}
	if !srv.SetInventoryAt(bx, by, bz, 3, protocol.ItemStack{ItemID: dirt, Count: 8}) {
		t.Fatal("the shulker box has no slot three to fill")
	}
	if !srv.SetInventoryAt(bx, by, bz, 13, protocol.ItemStack{ItemID: stick, Count: 4}) {
		t.Fatal("the shulker box has no slot thirteen to fill")
	}

	pickaxe, ok := registry.ItemID("minecraft:iron_pickaxe")
	if !ok {
		t.Fatal("the item registry has no iron pickaxe")
	}
	srv.GiveSlot("Packrat", player.HotbarSlot, protocol.ItemStack{ItemID: pickaxe, Count: 1})

	c.BreakBlock(bx, by, bz)
	change, item := c.WaitBreakSettled()
	if change.X != bx || change.Y != by || change.Z != bz {
		t.Errorf("block update at (%d, %d, %d), want the box that was broken", change.X, change.Y, change.Z)
	}
	if got := srv.BlockAt(bx, by, bz); got != 0 {
		t.Errorf("block after the break = %d, want 0 (air)", got)
	}
	if item.Stack.ItemID != box || item.Stack.Count != 1 {
		t.Errorf("the drop = %+v, want one shulker box (item %d)", item.Stack, box)
	}
	held := item.Stack.Container
	if len(held) != 14 {
		t.Fatalf("the drop's container holds %d entries, want the fourteen the last full slot runs to", len(held))
	}
	if held[3].ItemID != dirt || held[3].Count != 8 {
		t.Errorf("slot three of the drop = %+v, want eight dirt (item %d)", held[3], dirt)
	}
	if held[13].ItemID != stick || held[13].Count != 4 {
		t.Errorf("slot thirteen of the drop = %+v, want four sticks (item %d)", held[13], stick)
	}
	for i, stack := range held {
		if i != 3 && i != 13 && !stack.Empty() {
			t.Errorf("slot %d of the drop = %+v, want it empty", i, stack)
		}
	}

	c.Settle()
	items := srv.ItemsInDimension("minecraft:overworld")
	if len(items) != 1 || items[0].Item != "minecraft:shulker_box" {
		t.Errorf("the items the break left = %+v, want the shulker box alone", items)
	}
	if got := srv.InventoryAt(bx, by, bz); got != nil {
		t.Errorf("the shulker box still keeps slots after its break: %v", got)
	}
}

func TestAnOpenContainersLidIsReaskedEveryFiveTicks(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:chest", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()

	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpen(protocol.MenuGeneric9x3, true, 4, 64, 0)
	if action, param, block := w.ExpectLidAction(4, 64, 0); action != protocol.ChestActionLid || param != 1 || block != protocol.BlockChest {
		t.Errorf("the opening lid: action=%d param=%d block=%d, want lid 1 chest %d", action, param, block, protocol.BlockChest)
	}

	servertest.AwaitTicks(t, srv, 5)
	if action, param, _ := w.ExpectLidAction(4, 64, 0); action != protocol.ChestActionLid || param != 1 {
		t.Errorf("the first recheck: action=%d param=%d, want lid 1", action, param)
	}

	servertest.AwaitTicks(t, srv, 5)
	if action, param, _ := w.ExpectLidAction(4, 64, 0); action != protocol.ChestActionLid || param != 1 {
		t.Errorf("the second recheck: action=%d param=%d, want lid 1", action, param)
	}

	w.CloseWindow()
	w.ExpectWindowZero()
	action, param, _ := w.ExpectLidAction(4, 64, 0)
	for action == protocol.ChestActionLid && param == 1 {
		action, param, _ = w.ExpectLidAction(4, 64, 0)
	}
	if action != protocol.ChestActionLid || param != 0 {
		t.Errorf("the closing lid: action=%d param=%d, want lid 0", action, param)
	}
	var rechecks int
	servertest.AwaitTicks(t, srv, 6)
	w.SettleAndCollect(func(id int32, data []byte) {
		if id == protocol.IDPlayBlockAction {
			rechecks++
		}
	})
	if rechecks != 1 {
		t.Errorf("the closed chest sent %d lid actions after the close, want the one stale recheck the already-booked tick gives", rechecks)
	}
}

func TestCreativeBreakingAShulkerBoxDropsItOnlyWhenItHoldsSomething(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Packrat")
	c.MoveStep(0.5, 64, 0.5, true)

	box, ok := registry.ItemID("minecraft:shulker_box")
	if !ok {
		t.Fatal("the item registry has no shulker box")
	}
	dirt, ok := registry.ItemID("minecraft:dirt")
	if !ok {
		t.Fatal("the item registry has no dirt")
	}
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: box, Count: 1})
	for _, bx := range []int32{2, 4} {
		c.PlaceBlock(bx, 63, 2, protocol.FaceTop)
		c.ExpectBlockAck()
		c.SettleAndCollect(func(int32, []byte) {})
		if name, _ := servertest.StatePropsOf(t, srv, bx, 64, 2); name != "minecraft:shulker_box" {
			t.Fatalf("the box at x=%d stands as %s, want a shulker box", bx, name)
		}
	}
	if !srv.SetInventoryAt(2, 64, 2, 3, protocol.ItemStack{ItemID: dirt, Count: 8}) {
		t.Fatal("the shulker box has no slot three to fill")
	}

	c.MoveStep(-2.5, 64, 0.5, true)
	c.Settle()

	c.StartDiggingHere(4, 64, 2)
	c.Settle()
	if items := srv.ItemsInDimension("minecraft:overworld"); len(items) != 0 {
		t.Errorf("the empty box's break left %+v, want nothing", items)
	}

	c.StartDiggingHere(2, 64, 2)
	c.Settle()
	items := srv.ItemsInDimension("minecraft:overworld")
	if len(items) != 1 || items[0].Item != "minecraft:shulker_box" {
		t.Fatalf("the full box's break left %+v, want the shulker box alone", items)
	}
	if got := items[0].Stack.Container; len(got) != 4 || got[3].ItemID != dirt || got[3].Count != 8 {
		t.Errorf("the drop holds %+v, want eight dirt in slot three", got)
	}
}
