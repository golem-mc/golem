package containers

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

var copperChestNames = []string{
	"minecraft:copper_chest",
	"minecraft:exposed_copper_chest",
	"minecraft:weathered_copper_chest",
	"minecraft:oxidized_copper_chest",
	"minecraft:waxed_copper_chest",
	"minecraft:waxed_exposed_copper_chest",
	"minecraft:waxed_weathered_copper_chest",
	"minecraft:waxed_oxidized_copper_chest",
}

func copperChestState(t *testing.T, name string) uint16 {
	t.Helper()
	return registry.MustState(name, map[string]string{"facing": "north", "type": "single", "waterlogged": "false"})
}

func TestACopperChestOpensLikeAChest(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	if !srv.SetBlock(4, 64, 0, copperChestState(t, "minecraft:copper_chest")) {
		t.Fatal("the copper chest's chunk is not loaded")
	}

	w.UseBlock(4, 64, 0)
	if name, _, _, _ := w.AwaitChestSound(); name != "minecraft:block.copper_chest.open" {
		t.Errorf("the copper chest opened to the sound %q, want minecraft:block.copper_chest.open", name)
	}
	if slots := w.ExpectContainerOpen(protocol.MenuGeneric9x3, true, 4, 64, 0); len(slots) != 27+36 {
		t.Fatalf("the copper chest window has %d slots, want the chest's 27 and the player's 36", len(slots))
	}
	w.ExpectLidOf(4, 64, 0, 1, protocol.BlockCopperChestIDs["copper_chest"])
}

func TestACopperChestsHingeSoundFollowsItsStage(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	open := map[string]string{
		"minecraft:copper_chest":                 "minecraft:block.copper_chest.open",
		"minecraft:exposed_copper_chest":         "minecraft:block.copper_chest.open",
		"minecraft:weathered_copper_chest":       "minecraft:block.copper_chest_weathered.open",
		"minecraft:oxidized_copper_chest":        "minecraft:block.copper_chest_oxidized.open",
		"minecraft:waxed_copper_chest":           "minecraft:block.copper_chest.open",
		"minecraft:waxed_exposed_copper_chest":   "minecraft:block.copper_chest.open",
		"minecraft:waxed_weathered_copper_chest": "minecraft:block.copper_chest_weathered.open",
		"minecraft:waxed_oxidized_copper_chest":  "minecraft:block.copper_chest_oxidized.open",
	}
	for i, name := range copperChestNames {
		x := int32(4 + i)
		if !srv.SetBlock(x, 64, 0, copperChestState(t, name)) {
			t.Fatalf("%s's chunk is not loaded", name)
		}
		w.FacePlayer(float64(x)+0.5, 64, 3.5, 0, 0)
		w.UseBlock(x, 64, 0)
		if got, _, _, _ := w.AwaitChestSound(); got != open[name] {
			t.Errorf("%s opened to the sound %q, want %q", name, got, open[name])
		}
		w.ExpectContainerOpen(protocol.MenuGeneric9x3, true, x, 64, 0)
		w.CloseWindow()
		w.ExpectWindowZero()
		wantClose := open[name][:len(open[name])-len(".open")] + ".close"
		if got, _, _, _ := w.AwaitChestSound(); got != wantClose {
			t.Errorf("%s closed to the sound %q, want %q", name, got, wantClose)
		}
	}
}

func TestAHopperPullsAcrossCopperChestHalvesOnlyWhenTheirVariantsMatch(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowedOps(t, servertest.BlockTestConfig())
	servertest.HoldTicks(t, srv)

	w.ChatCommand("setblock 5 64 0 minecraft:hopper[facing=down] strict")
	w.ExpectCommandFeedback("commands.setblock.success", "5", "64", "0")
	w.ChatCommand("setblock 5 65 0 minecraft:exposed_copper_chest[facing=north,type=right] strict")
	w.ExpectCommandFeedback("commands.setblock.success", "5", "65", "0")
	w.ChatCommand(`setblock 4 65 0 minecraft:copper_chest[facing=north,type=left]{Items:[{Slot:0b,id:"minecraft:stone",count:1}]} strict`)
	w.ExpectCommandFeedback("commands.setblock.success", "4", "65", "0")

	stone := servertest.ItemStack(t, "minecraft:stone", 1)
	servertest.RunTicks(t, srv, 2)
	if got := srv.InventoryAt(5, 64, 0); len(got) != 5 || !servertest.NothingIn(got) {
		t.Fatalf("hopper slots = %v, want five empty slots beneath mismatched halves", got)
	}
	if got := srv.InventoryAt(4, 65, 0); len(got) != 27 || !got[0].Equal(stone) {
		t.Fatalf("left half slots = %v, want the stone to stay in slot 0", got)
	}

	w.ChatCommand(`setblock 5 65 0 minecraft:copper_chest[facing=north,type=right]{Items:[{Slot:0b,id:"minecraft:dirt",count:1}]} strict`)
	w.ExpectCommandFeedback("commands.setblock.success", "5", "65", "0")

	dirt := servertest.ItemStack(t, "minecraft:dirt", 1)
	servertest.RunTicks(t, srv, 9) // first pull and the next after its cooldown
	if got := srv.InventoryAt(5, 64, 0); len(got) != 5 || !got[0].Equal(dirt) || !got[1].Equal(stone) {
		t.Errorf("hopper slots = %v, want dirt from the right half then stone from the left half", got)
	}
}
