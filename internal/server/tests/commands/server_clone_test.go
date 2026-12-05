package commands

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func expectCloneFeedback(t *testing.T, c *servertest.Client, count int64) {
	t.Helper()
	servertest.ExpectFeedbackSoon(t, c, nil, "commands.clone.success", protocol.Text{Number: &count})
}

func TestCloneCopiesARegionToItsDestination(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	glowstone, ok := registry.FindState("minecraft:glowstone", nil)
	if !ok {
		t.Fatal("the registry has no glowstone")
	}
	if !srv.SetBlock(20, 70, 20, glowstone) || !srv.SetBlock(21, 70, 20, glowstone) {
		t.Fatal("the world did not take the glowstone")
	}

	c.ChatCommand("clone 20 70 20 21 70 20 40 70 40")
	expectCloneFeedback(t, c, 2)
	for x := int32(40); x <= 41; x++ {
		if got := srv.BlockAt(x, 70, 40); got != glowstone {
			t.Errorf("block at (%d, 70, 40) = %d, want %d (glowstone)", x, got, glowstone)
		}
	}

	c.ChatCommand("clone 20 70 20 21 70 20 40 70 40")
	expectCloneFeedback(t, c, 2)
	c.Disconnect()
}

func TestCloneModesShapeTheCopy(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	stone, ok := registry.FindState("minecraft:stone", nil)
	if !ok {
		t.Fatal("the registry has no stone")
	}
	glass, ok := registry.FindState("minecraft:glass", nil)
	if !ok {
		t.Fatal("the registry has no glass")
	}
	srv.SetBlock(20, 70, 20, stone)
	srv.SetBlock(21, 70, 20, stone)
	for x := int32(30); x <= 31; x++ {
		for z := int32(30); z <= 31; z++ {
			for y := int32(70); y <= 71; y++ {
				srv.SetBlock(x, y, z, glass)
			}
		}
	}

	c.ChatCommand("clone 20 70 20 21 70 21 30 70 30 masked")
	expectCloneFeedback(t, c, 2)
	for x := int32(30); x <= 31; x++ {
		z := int32(30)
		if want := stone; srv.BlockAt(x, 70, z) != want {
			t.Errorf("block at (%d, 70, 30) = %d, want %d (stone)", x, srv.BlockAt(x, 70, z), want)
		}
		for _, y := range []int32{71, 70} {
			if got := srv.BlockAt(x, y, 31); got != glass {
				t.Errorf("masked copy touched (%d, %d, 31): block = %d, want the glass it stood", x, y, got)
			}
		}
		if got := srv.BlockAt(x, 71, 30); got != glass {
			t.Errorf("masked copy touched (%d, 71, 30): block = %d, want the glass it stood", x, got)
		}
	}

	c.ChatCommand("clone 20 70 20 21 70 20 40 70 40 filtered minecraft:glass")
	servertest.AwaitCommandFailure(t, c, "commands.clone.failed")
	c.ChatCommand("clone 20 70 20 21 70 20 40 70 40 filtered minecraft:stone")
	expectCloneFeedback(t, c, 2)
	for x := int32(40); x <= 41; x++ {
		if got := srv.BlockAt(x, 70, 40); got != stone {
			t.Errorf("block at (%d, 70, 40) = %d, want %d (stone)", x, got, stone)
		}
	}

	logY, ok := registry.FindState("minecraft:oak_log", map[string]string{"axis": "y"})
	if !ok {
		t.Fatal("the registry has no standing oak log")
	}
	logX, ok := registry.FindState("minecraft:oak_log", map[string]string{"axis": "x"})
	if !ok {
		t.Fatal("the registry has no lying oak log")
	}
	srv.SetBlock(20, 72, 20, logY)
	srv.SetBlock(20, 73, 20, logX)
	c.ChatCommand("clone 20 72 20 20 73 20 50 72 50 filtered minecraft:oak_log[axis=y]")
	expectCloneFeedback(t, c, 1)
	if got := srv.BlockAt(50, 72, 50); got != logY {
		t.Errorf("block at (50, 72, 50) = %d, want %d (the standing log)", got, logY)
	}
	if got := srv.BlockAt(50, 73, 50); got != 0 {
		t.Errorf("block at (50, 73, 50) = %d, want air: the lying log was not picked", got)
	}

	birch, ok := registry.FindState("minecraft:birch_log", nil)
	if !ok {
		t.Fatal("the registry has no birch log")
	}
	srv.SetBlock(24, 80, 24, birch)
	srv.SetBlock(25, 80, 24, stone)
	c.ChatCommand("clone 24 80 24 25 80 24 60 80 60 filtered #minecraft:logs")
	expectCloneFeedback(t, c, 1)
	if got := srv.BlockAt(60, 80, 60); got != birch {
		t.Errorf("block at (60, 80, 60) = %d, want %d (the birch log)", got, birch)
	}
	if got := srv.BlockAt(61, 80, 60); got != 0 {
		t.Errorf("block at (61, 80, 60) = %d, want air: the stone was not picked", got)
	}
	c.Disconnect()
}

func TestCloneMovesTheSourceAndForceOverlapsIt(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	stone, ok := registry.FindState("minecraft:stone", nil)
	if !ok {
		t.Fatal("the registry has no stone")
	}
	srv.SetBlock(20, 70, 20, stone)
	srv.SetBlock(21, 70, 20, stone)

	c.ChatCommand("clone 20 70 20 21 70 20 20 70 20 replace move")
	expectCloneFeedback(t, c, 2)
	for x := int32(20); x <= 21; x++ {
		if got := srv.BlockAt(x, 70, 20); got != stone {
			t.Errorf("move onto itself left (%d, 70, 20) = %d, want %d (stone)", x, got, stone)
		}
	}

	c.ChatCommand("clone 20 70 20 21 70 20 40 70 40 replace move")
	expectCloneFeedback(t, c, 2)
	for x := int32(40); x <= 41; x++ {
		if got := srv.BlockAt(x, 70, 40); got != stone {
			t.Errorf("block at (%d, 70, 40) = %d, want %d (stone)", x, got, stone)
		}
	}
	for x := int32(20); x <= 21; x++ {
		if got := srv.BlockAt(x, 70, 20); got != 0 {
			t.Errorf("the moved-from block at (%d, 70, 20) = %d, want air", x, got)
		}
	}

	c.ChatCommand("clone 40 70 40 41 70 40 41 70 40")
	servertest.AwaitCommandFailure(t, c, "commands.clone.overlap")
	c.ChatCommand("clone 40 70 40 41 70 40 41 70 40 replace force")
	expectCloneFeedback(t, c, 2)
	c.Disconnect()
}

func TestCloneCarriesTheBlockEntitiesOfItsCells(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	if !srv.PlaceContainer(5, 70, 5, "minecraft:chest") {
		t.Fatal("the chest would not stand up")
	}
	if !srv.SetInventoryAt(5, 70, 5, 0, servertest.ItemStack(t, "minecraft:diamond", 3)) {
		t.Fatal("the chest would not take the diamonds")
	}

	diamonds := servertest.ItemStack(t, "minecraft:diamond", 3)

	c.ChatCommand("clone 5 70 5 5 70 5 8 70 8")
	expectCloneFeedback(t, c, 1)
	got := srv.InventoryAt(8, 70, 8)
	if len(got) == 0 || got[0].ItemID != diamonds.ItemID || got[0].Count != 3 {
		t.Errorf("the copied chest holds %+v, want its three diamonds", got)
	}
	if still := srv.InventoryAt(5, 70, 5); len(still) == 0 || still[0].ItemID != diamonds.ItemID || still[0].Count != 3 {
		t.Errorf("the chest that was copied holds %+v, want it untouched", still)
	}

	c.ChatCommand("clone 8 70 8 8 70 8 11 70 11 masked move")
	expectCloneFeedback(t, c, 1)
	got = srv.InventoryAt(11, 70, 11)
	if len(got) == 0 || got[0].ItemID != diamonds.ItemID || got[0].Count != 3 {
		t.Errorf("the moved chest holds %+v, want its three diamonds", got)
	}
	if srv.HasBlockEntity(8, 70, 8) {
		t.Error("the moved-from chest kept a block entity")
	}
	if block := srv.BlockAt(8, 70, 8); block != 0 {
		t.Errorf("the moved-from block = %d, want air", block)
	}
	c.Disconnect()
}
