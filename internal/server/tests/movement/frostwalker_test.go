package movement

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func frostWalkerPondServer(t *testing.T, name string, boots protocol.ItemStack, setup ...func(*server.Server)) (*server.Server, func() *servertest.Client, *servertest.Client) {
	t.Helper()
	srv, connect := servertest.Start(t, servertest.EnvironmentConfig(), setup...)
	servertest.StopTicking(t, srv)
	t.Cleanup(srv.HoldChunk(0, 76))
	t.Cleanup(srv.HoldChunk(0, 80))
	c := connect()
	c.ViewAsk = 6
	c.JoinAs(name)
	srv.GiveSlot(name, player.ArmorSlot+3, boots)
	water := servertest.BlockState(t, "minecraft:water")
	for x := int32(0); x <= 12; x++ {
		for z := int32(76); z <= 88; z++ {
			if !srv.SetBlock(x, 63, z, water) {
				t.Fatal("the pond's chunk was not loaded")
			}
		}
	}
	if !srv.SetBlock(2, 64, 79, servertest.BlockState(t, "minecraft:glass")) {
		t.Fatal("the pond's chunk was not loaded")
	}
	return srv, connect, c
}

func frostWalkerPond(t *testing.T, name string, boots protocol.ItemStack, setup ...func(*server.Server)) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, _, c := frostWalkerPondServer(t, name, boots, setup...)
	return srv, c
}

func frostWalkerDisk(x, feetY, z float64, radius int) map[[3]int32]bool {
	cells := map[[3]int32]bool{}
	y := int32(math.Floor(feetY)) - 1
	for cx := int32(math.Floor(x)) - int32(radius); cx <= int32(math.Floor(x))+int32(radius); cx++ {
		for cz := int32(math.Floor(z)) - int32(radius); cz <= int32(math.Floor(z))+int32(radius); cz++ {
			dx, dz := x-float64(cx)-0.5, z-float64(cz)-0.5
			if dx*dx+dz*dz < float64(radius*radius) {
				cells[[3]int32{cx, y, cz}] = true
			}
		}
	}
	return cells
}

func blockUpdatesAfter(t *testing.T, c *servertest.Client) map[[3]int32][]uint16 {
	t.Helper()
	updates := map[[3]int32][]uint16{}
	c.SettleAndCollect(func(id int32, data []byte) {
		for _, ch := range servertest.BlockChangesIn(t, id, data) {
			cell := [3]int32{ch.X, ch.Y, ch.Z}
			updates[cell] = append(updates[cell], ch.State)
		}
	})
	return updates
}

func checkTheFrozenSetsAreEqual(t *testing.T, srv *server.Server, updates map[[3]int32][]uint16, want map[[3]int32]bool) {
	t.Helper()
	frozen := servertest.BlockStateWith(t, "minecraft:frosted_ice", "age=0")
	seen := map[[3]int32]bool{}
	for cell, states := range updates {
		if len(states) != 1 || states[0] != frozen {
			t.Errorf("cell %v was updated to %v, want one update to the frosted ice of age zero", cell, states)
		}
		seen[cell] = true
		if !want[cell] {
			t.Errorf("cell %v changed, want it left alone", cell)
		}
	}
	for cell := range want {
		if seen[cell] {
			continue
		}
		t.Errorf("cell %v saw no block update, want it frozen", cell)
		if got := srv.BlockAt(cell[0], cell[1], cell[2]); got != frozen {
			t.Errorf("cell %v holds state %d in the world, want the frosted ice %d", cell, got, frozen)
		}
	}
}

func TestFrostWalkerFreezesTheWaterAroundAStep(t *testing.T) {
	t.Parallel()
	srv, c := frostWalkerPond(t, "Iceman", servertest.EnchantedStack(t, "minecraft:diamond_boots", "minecraft:frost_walker", 2))
	water := servertest.BlockState(t, "minecraft:water")

	c.MoveToGround(4.5, 64, 80.5, true)
	disk := frostWalkerDisk(4.5, 64, 80.5, 4)
	delete(disk, [3]int32{2, 63, 79})
	checkTheFrozenSetsAreEqual(t, srv, blockUpdatesAfter(t, c), disk)

	for _, cell := range [][3]int32{{0, 63, 80}, {9, 63, 80}, {2, 63, 79}} {
		if got := srv.BlockAt(cell[0], cell[1], cell[2]); got != water {
			t.Errorf("cell %v holds state %d, want the water left alone", cell, got)
		}
	}

	c.MoveToGround(6.5, 64, 80.5, true)
	second := frostWalkerDisk(6.5, 64, 80.5, 4)
	delete(second, [3]int32{2, 63, 79})
	for cell := range disk {
		delete(second, cell)
	}
	checkTheFrozenSetsAreEqual(t, srv, blockUpdatesAfter(t, c), second)
}

func TestTheFrozenIceOfAFrostWalkerStepMeltsOnSchedule(t *testing.T) {
	t.Parallel()
	srv, c := frostWalkerPond(t, "Thawer", servertest.EnchantedStack(t, "minecraft:diamond_boots", "minecraft:frost_walker", 2))
	frozen := servertest.BlockStateWith(t, "minecraft:frosted_ice", "age=0")

	c.MoveToGround(4.5, 64, 80.5, true)
	blockUpdatesAfter(t, c)
	if got := srv.BlockAt(4, 63, 80); got != frozen {
		t.Fatalf("the step left state %d under the feet, want the frosted ice of age zero", got)
	}
	srv.WaitRelights()
	melted := false
	for range 1000 {
		srv.RunTick()
		name, _, _ := registry.BlockStateName(srv.BlockAt(4, 63, 80))
		if name == "minecraft:water" {
			melted = true
			break
		}
	}
	if !melted {
		t.Fatal("the frosted ice under the feet had not melted back to water within a thousand ticks")
	}
}

func TestUnenchantedBootsLeaveTheWaterAlone(t *testing.T) {
	t.Parallel()
	srv, c := frostWalkerPond(t, "Barefoot", servertest.ItemStack(t, "minecraft:diamond_boots", 1))
	water := servertest.BlockState(t, "minecraft:water")

	for _, step := range [][2]float64{{4.5, 80.5}, {6.5, 80.5}} {
		c.MoveToGround(step[0], 64, step[1], true)
		if updates := blockUpdatesAfter(t, c); len(updates) != 0 {
			t.Errorf("%d block updates arrived under unenchanted boots, want none", len(updates))
		}
	}
	for _, cell := range [][3]int32{{4, 63, 80}, {6, 63, 80}, {9, 63, 80}} {
		if got := srv.BlockAt(cell[0], cell[1], cell[2]); got != water {
			t.Errorf("cell %v holds state %d under unenchanted boots, want the water", cell, got)
		}
	}
}

func TestFrostWalkerBootsHoldTheHotFloorOff(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.EnvironmentConfig())
	tick := servertest.StopTicking(t, srv)
	c := connect()
	entityID := c.JoinAs("Soles")
	srv.SetFood("Soles", 17)
	srv.GiveSlot("Soles", player.ArmorSlot+3, servertest.EnchantedStack(t, "minecraft:diamond_boots", "minecraft:frost_walker", 2))
	if !srv.SetBlock(20, 63, 50, servertest.BlockState(t, "minecraft:magma_block")) {
		t.Fatal("the magma's chunk was not loaded")
	}
	c.MoveToGround(20.5, 64, 50.5, true)
	c.Settle()

	tick(20)
	if n := servertest.DrainDamage(c); n != 0 {
		t.Errorf("%d damage events arrived through frost walker boots, want the sear held off", n)
	}
	if got := srv.PlayerHealth("Soles"); got != 20 {
		t.Errorf("a body in frost walker boots stood down to %v health, want the whole twenty", got)
	}

	srv.GiveSlot("Soles", player.ArmorSlot+3, protocol.ItemStack{})
	c.Settle()
	tick(1)
	if got := c.ExpectHealth(); got.Health != 19 {
		t.Errorf("after a tick on the magma barefoot: health=%v, want 19", got.Health)
	}
	c.ExpectDamageEvent(entityID, "minecraft:hot_floor", 0)
}

func seenFrozen(t *testing.T, updates map[[3]int32][]uint16, cell [3]int32) bool {
	t.Helper()
	states, ok := updates[cell]
	return ok && len(states) == 1 && states[0] == servertest.BlockStateWith(t, "minecraft:frosted_ice", "age=0")
}
