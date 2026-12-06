package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/registry"
)

func loadCooking(t *testing.T, srv *server.Server, w *servertest.WindowedClient, block string, menu, beType int32, input string, count, coal int32) {
	t.Helper()
	w.SetCreativeSlot(36, servertest.ItemStack(t, block, 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.SettleKeeping()
	srv.FlushBlockAcks()
	w.ExpectBlockAck()
	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpenType(menu, beType, 4, 64, 0)

	w.SetCreativeSlot(36, servertest.ItemStack(t, input, count))
	w.Click(30, 0, protocol.ClickModeQuickMove)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		0:  servertest.ItemStack(t, input, count),
		30: protocol.ItemStack{},
	}, protocol.ItemStack{})
	w.SetCreativeSlot(37, servertest.ItemStack(t, "minecraft:coal", coal))
	w.Click(31, 0, protocol.ClickModeQuickMove)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		1:  servertest.ItemStack(t, "minecraft:coal", coal),
		31: protocol.ItemStack{},
	}, protocol.ItemStack{})

	w.CloseWindow()
	w.ExpectWindowZero()
}

func TestABlastFurnaceAndASmokerRunTheirOwnRecipeAtDoubleSpeed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, block, input, recipe, output string
		menu                               int32
		entity                             int32
	}{
		{"blast furnace", "minecraft:blast_furnace", "minecraft:raw_iron", "minecraft:iron_ingot_from_blasting_raw_iron", "minecraft:iron_ingot", protocol.MenuBlastFurnace, protocol.BlockEntityBlastFurnace},
		{"smoker", "minecraft:smoker", "minecraft:beef", "minecraft:cooked_beef_from_smoking", "minecraft:cooked_beef", protocol.MenuSmoker, protocol.BlockEntitySmoker},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())
			servertest.StopTheLoop(t, srv)
			loadCooking(t, srv, w, tc.block, tc.menu, tc.entity, tc.input, 1, 1)

			runTheSmelts(t, srv, 99)
			if got := srv.InventoryAt(4, 64, 0); len(got) != 3 || !got[2].Empty() {
				t.Errorf("after 99 ticks the output = %+v, want it still empty", got)
			}

			runTheSmelts(t, srv, 1)
			used, ok := srv.FurnaceRecipesUsed(4, 64, 0)
			if !ok {
				t.Fatal("the block entity went missing")
			}
			if len(used) != 1 || used[tc.recipe] != 1 {
				t.Errorf("the smelting history = %v, want one of %s", used, tc.recipe)
			}
			if got := srv.InventoryAt(4, 64, 0); len(got) != 3 || !got[2].Equal(servertest.ItemStack(t, tc.output, 1)) {
				t.Errorf("the output = %+v, want one %s", got, tc.output)
			}
		})
	}
}

func TestTheBrewingStandOpensItsFiveSlots(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:brewing_stand", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	w.UseBlock(4, 64, 0)
	slots := w.ExpectContainerOpenType(protocol.MenuBrewingStand, protocol.BlockEntityBrewingStand, 4, 64, 0)
	if len(slots) != 5+36 {
		w.T.Errorf("the brewing stand window has %d slots, want its 5 and the player's 36", len(slots))
	}
	for i, stack := range slots[:5] {
		if !stack.Empty() {
			w.T.Errorf("brewing stand slot %d = %+v, want nothing in it yet", i, stack)
		}
	}

	srv.StopTick()

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:blaze_powder", 60))
	w.Click(5+27, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{5 + 27: {}}, servertest.ItemStack(t, "minecraft:blaze_powder", 60))
	w.Click(4, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{4: servertest.ItemStack(t, "minecraft:blaze_powder", 60)}, protocol.ItemStack{})

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:blaze_powder", 10))
	w.Click(5+27, 0, protocol.ClickModeQuickMove)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		4:      servertest.ItemStack(t, "minecraft:blaze_powder", 64),
		5 + 27: servertest.ItemStack(t, "minecraft:blaze_powder", 6),
	}, protocol.ItemStack{})
}

func smeltedBlastFurnace(t *testing.T, srv *server.Server, w *servertest.WindowedClient) {
	t.Helper()
	servertest.StopTheLoop(t, srv)
	loadCooking(t, srv, w, "minecraft:blast_furnace", protocol.MenuBlastFurnace,
		protocol.BlockEntityBlastFurnace, "minecraft:raw_iron", 10, 2)
	runTheSmelts(t, srv, 10*100+2)

	const blasting = "minecraft:iron_ingot_from_blasting_raw_iron"
	used, ok := srv.FurnaceRecipesUsed(4, 64, 0)
	if !ok {
		t.Fatal("the blast furnace's block entity went missing")
	}
	if len(used) != 1 || used[blasting] != 10 {
		t.Errorf("the blast furnace's smelting history = %v, want ten of the blasting recipe", used)
	}
	if got := srv.InventoryAt(4, 64, 0); len(got) != 3 || !got[2].Equal(servertest.ItemStack(t, "minecraft:iron_ingot", 10)) {
		t.Errorf("the blast furnace's output = %+v, want ten ingots", got)
	}
}

func openBrewingStand(t *testing.T, srv *server.Server, w *servertest.WindowedClient) []protocol.ItemStack {
	t.Helper()
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:brewing_stand", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.SettleKeeping()
	srv.FlushBlockAcks()
	w.ExpectBlockAck()
	w.UseBlock(4, 64, 0)
	return w.ExpectContainerOpenType(protocol.MenuBrewingStand, protocol.BlockEntityBrewingStand, 4, 64, 0)
}

func PotionBottle(t *testing.T, item, potion string) protocol.ItemStack {
	t.Helper()
	var contents protocol.Buffer
	contents.PutBool(true)
	contents.PutVarInt(registry.MustPotion(potion))
	contents.PutBool(false) // no custom colour
	contents.PutVarInt(0)   // no custom effects
	contents.PutBool(false) // no custom name
	return protocol.ItemStack{
		ItemID: servertest.ItemID(t, item),
		Count:  1,
		Raw: []protocol.RawComponent{{
			Type: protocol.DataComponentPotionContents,
			Data: contents.Bytes(),
		}},
	}
}

func placeBrewingStand(t *testing.T, srv *server.Server, w *servertest.WindowedClient) {
	t.Helper()
	servertest.StopTheLoop(t, srv)
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:brewing_stand", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.SettleKeeping()
	srv.FlushBlockAcks()
	w.ExpectBlockAck()
}

func standSlot(t *testing.T, srv *server.Server, slot int, stack protocol.ItemStack) {
	t.Helper()
	if !srv.SetInventoryAt(4, 64, 0, slot, stack) {
		t.Fatalf("could not fill the brewing stand's slot %d", slot)
	}
}

func loadBrewingStand(t *testing.T, srv *server.Server) {
	t.Helper()
	standSlot(t, srv, 0, servertest.PotionBottle(t, "minecraft:potion", "minecraft:water"))
	standSlot(t, srv, 3, servertest.ItemStack(t, "minecraft:nether_wart", 1))
	standSlot(t, srv, 4, servertest.ItemStack(t, "minecraft:blaze_powder", 1))
}

func TestABrewingStandBrewsAnAwkwardPotion(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())
	placeBrewingStand(t, srv, w)
	loadBrewingStand(t, srv)

	servertest.TickBlockEntitiesByHand(srv, 1)
	brewTime, fuel, ok := srv.BrewingAt(4, 64, 0)
	if !ok {
		t.Fatal("the brewing stand's block entity went missing")
	}
	if brewTime != 400 || fuel != 19 {
		t.Errorf("after the first tick, the brew = (%d ticks left, %d fuel power), want (400, 19)",
			brewTime, fuel)
	}
	if got := srv.InventoryAt(4, 64, 0); len(got) != 5 || !got[4].Empty() {
		t.Errorf("the stand holds %+v, want the blaze powder loaded as fuel", got)
	}
	if _, props := servertest.StatePropsOf(t, srv, 4, 64, 0); props["has_bottle_0"] != "true" {
		t.Error("the brewing stand's block does not draw its bottle")
	}

	servertest.TickBlockEntitiesByHand(srv, 399)
	brewTime, fuel, _ = srv.BrewingAt(4, 64, 0)
	if brewTime != 1 || fuel != 19 {
		t.Errorf("after 400 ticks, the brew = (%d ticks left, %d fuel power), want (1, 19)",
			brewTime, fuel)
	}

	servertest.TickBlockEntitiesByHand(srv, 1)
	w.AwaitWindowPackets(func(id int32, data []byte) bool {
		if id != protocol.IDPlayWorldEvent {
			return false
		}
		r := protocol.NewReader(data)
		if r.ReadI32() != protocol.WorldEventBrewing {
			return false
		}
		x, y, z := r.ReadPosition()
		if x != 4 || y != 64 || z != 0 {
			w.T.Errorf("the brew event played at (%d,%d,%d), want the stand", x, y, z)
		}
		return true
	})
	awkward := servertest.PotionBottle(t, "minecraft:potion", "minecraft:awkward")
	got := srv.InventoryAt(4, 64, 0)
	if len(got) != 5 || !got[0].Equal(awkward) {
		t.Errorf("the brewed stand holds %+v, want the awkward potion in slot 0", got)
	}
	for slot, stack := range got[1:] {
		if !stack.Empty() {
			t.Errorf("slot %d = %+v, want the ingredient and the fuel spent and no other bottle", slot+1, stack)
		}
	}
	if brewTime, fuel, _ := srv.BrewingAt(4, 64, 0); brewTime != 0 || fuel != 19 {
		t.Errorf("after the brew, the stand = (%d ticks left, %d fuel power), want (0, 19)",
			brewTime, fuel)
	}
	if _, props := servertest.StatePropsOf(t, srv, 4, 64, 0); props["has_bottle_0"] != "true" {
		t.Error("the brewed bottle is not drawn on the block")
	}

	servertest.TickBlockEntitiesByHand(srv, 5)
	if brewTime, fuel, _ := srv.BrewingAt(4, 64, 0); brewTime != 0 || fuel != 19 {
		t.Errorf("after the brew, five more ticks moved it to (%d, %d), want no second brew",
			brewTime, fuel)
	}
}

func openCrafter(t *testing.T, w *servertest.WindowedClient) []protocol.ItemStack {
	t.Helper()
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:crafter", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	return openCrafterWindow(t, w)
}

func openCrafterWindow(t *testing.T, w *servertest.WindowedClient) []protocol.ItemStack {
	t.Helper()
	w.UseBlock(4, 64, 0)
	return w.ExpectContainerOpenType(protocol.MenuCrafter, protocol.BlockEntityCrafter, 4, 64, 0)
}

func toggleCrafterSlot(w *servertest.WindowedClient, slot int32, enabled bool) {
	w.Send(protocol.IDPlayContainerSlotStateChanged, func(b *protocol.Buffer) {
		b.PutVarInt(slot)
		b.PutVarInt(w.Window)
		b.PutBool(enabled)
	})
}

func TestAHopperSpreadsIntoACrafter(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:crafter", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:hopper", 1))
	w.Sneak(true)
	w.PlaceBlock(4, 64, 0, protocol.FaceTop)
	w.Sneak(false)
	w.ExpectBlockAck()
	srv.StopTick()

	dirt := servertest.ItemStack(t, "minecraft:dirt", 1)
	cobble := servertest.ItemStack(t, "minecraft:cobblestone", 1)
	srv.SetInventoryAt(4, 64, 0, 0, servertest.ItemStack(t, "minecraft:dirt", 3))
	srv.SetInventoryAt(4, 64, 0, 1, dirt)
	for slot := 2; slot < 9; slot++ {
		srv.SetInventoryAt(4, 64, 0, slot, cobble)
	}
	srv.SetInventoryAt(4, 65, 0, 0, dirt)

	servertest.TickBlockEntitiesByHand(srv, 1)
	got := srv.InventoryAt(4, 64, 0)
	if len(got) != 9 || got[1].Count != 2 {
		t.Errorf("the crafter grid = %+v, want the dirt evened onto the count-one slot 1", got)
	}
	if got[0].Count != 3 {
		t.Errorf("crafter slot 0 = %d dirt, want the 3 it held", got[0].Count)
	}
}
