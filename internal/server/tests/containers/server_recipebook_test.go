package containers

import (
	"fmt"
	"github.com/golem-mc/golem/internal/server/servertest"
	"maps"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

var craftingTableRecipe = displayID("minecraft:crafting_table")

var oakPlanksRecipe = displayID("minecraft:oak_planks")

var oakBoatRecipe = displayID("minecraft:oak_boat")

func displayID(name string) int32 {
	display := registry.CraftingDisplayOfName(name)
	if display == nil {
		panic("the display table carries no " + name)
	}
	return display.ID
}

func TestTheRecipeBookFillsThePlayersOwnGrid(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.SurvivalTestConfig())

	planks := servertest.ItemStack(t, "minecraft:oak_planks", 5)
	srv.GiveSlot("Testificate", 36, planks)

	slots, ghost := w.PlaceRecipe(craftingTableRecipe, w.Window, false)
	if ghost != nil {
		t.Error("a placement the inventory could pay was answered with the ghost recipe")
	}
	want := map[int16]protocol.ItemStack{
		0:  servertest.ItemStack(t, "minecraft:crafting_table", 1),
		1:  servertest.ItemStack(t, "minecraft:oak_planks", 1),
		2:  servertest.ItemStack(t, "minecraft:oak_planks", 1),
		3:  servertest.ItemStack(t, "minecraft:oak_planks", 1),
		4:  servertest.ItemStack(t, "minecraft:oak_planks", 1),
		36: servertest.ItemStack(t, "minecraft:oak_planks", 1),
	}
	for slot, stack := range want {
		if got, ok := slots[slot]; !ok {
			t.Errorf("slot %d was never corrected, want %+v", slot, stack)
		} else if !got.Equal(stack) {
			t.Errorf("slot %d = %+v, want %+v", slot, got, stack)
		}
	}
	if len(slots) != len(want) {
		t.Errorf("the placement corrected %d slots (%v), want the %d it touched", len(slots), slots, len(want))
	}
}

func TestTheRecipeBookFillsACraftingTablesGrid(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.SurvivalTestConfig())

	srv.GiveSlot("Testificate", 36, servertest.ItemStack(t, "minecraft:crafting_table", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()

	planks := servertest.ItemStack(t, "minecraft:oak_planks", 5)
	srv.GiveSlot("Testificate", 36, planks)
	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpen(protocol.MenuCrafting, false, 0, 0, 0)

	slots, ghost := w.PlaceRecipe(craftingTableRecipe, w.Window, false)
	if ghost != nil {
		t.Error("a placement the inventory could pay was answered with the ghost recipe")
	}
	want := map[int16]protocol.ItemStack{
		0:  servertest.ItemStack(t, "minecraft:crafting_table", 1),
		1:  servertest.ItemStack(t, "minecraft:oak_planks", 1),
		2:  servertest.ItemStack(t, "minecraft:oak_planks", 1),
		4:  servertest.ItemStack(t, "minecraft:oak_planks", 1),
		5:  servertest.ItemStack(t, "minecraft:oak_planks", 1),
		37: servertest.ItemStack(t, "minecraft:oak_planks", 1),
	}
	for slot, stack := range want {
		if got, ok := slots[slot]; !ok {
			t.Errorf("slot %d was never corrected, want %+v", slot, stack)
		} else if !got.Equal(stack) {
			t.Errorf("slot %d = %+v, want %+v", slot, got, stack)
		}
	}
	for _, empty := range []int16{3, 6, 7, 8, 9} {
		if got, ok := slots[empty]; ok {
			t.Errorf("slot %d = %+v, want the placement to leave it alone", empty, got)
		}
	}
}

func knowsSmelting(t *testing.T) *config.Config {
	t.Helper()
	cfg := servertest.SurvivalTestConfig()
	cfg.LevelName = t.TempDir()
	servertest.WritePlayerFile(t, servertest.PlayerFile(cfg.LevelName, "Testificate"), nbt.Compound{
		"recipeBook": nbt.Compound{
			"recipes": nbt.List{Elem: nbt.TypeString,
				Items: []nbt.Tag{nbt.String("minecraft:iron_ingot_from_smelting_raw_iron")}},
		},
	})
	return cfg
}

func readBookSquareItems(t *testing.T, r *protocol.Reader) []int32 {
	t.Helper()
	if typ := r.ReadVarInt(); typ != 6 {
		t.Fatalf("square display type = %d, want 6 (tag)", typ)
	}
	n := r.ReadVarInt()
	if n == 0 {
		t.Fatalf("the square names tag %q, want an item list", r.ReadString(32767))
	}
	items := make([]int32, 0, n-1)
	for range n - 1 {
		items = append(items, r.ReadVarInt())
	}
	return items
}

func TestTheRecipeBookFillsAFurnacesInput(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, knowsSmelting(t))
	srv.GiveSlot("Testificate", 36, servertest.ItemStack(t, "minecraft:furnace", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpenType(protocol.MenuFurnace, protocol.BlockEntityFurnace, 4, 64, 0)
	recipe := registry.FurnaceDisplayOfName("minecraft:iron_ingot_from_smelting_raw_iron").ID

	if _, ghost := w.PlaceRecipe(recipe, w.Window, false); ghost == nil {
		t.Error("a placement with no raw iron was not answered with the ghost recipe")
	}
	srv.GiveSlot("Testificate", 36, servertest.ItemStack(t, "minecraft:raw_iron", 3))
	slots, ghost := w.PlaceRecipe(recipe, w.Window, false)
	if ghost != nil {
		t.Error("a placement the inventory could pay was answered with the ghost recipe")
	}
	if got, want := slots[0], servertest.ItemStack(t, "minecraft:raw_iron", 1); !got.Equal(want) {
		t.Errorf("furnace slot 0 = %+v, want %+v", got, want)
	}
}

func TestTheRecipeBookPlacesAShapelessRecipe(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalTestConfig()
	cfg.LevelName = t.TempDir()
	before := servertest.InstallPlayerFixture(t, cfg, "Packrat", "vanilla-inventory.dat")

	srv, connect := servertest.Start(t, cfg)
	c := connect()
	c.Login("Packrat")
	c.Configure()
	c.ReadThroughJoin("Packrat")
	pos, _ := nbt.Get[nbt.List](before, "Pos")
	var at [3]float64
	for i, item := range pos.Items {
		if v, ok := item.(nbt.Double); ok {
			at[i] = float64(v)
		}
	}
	x, y, z := int32(at[0]), int32(at[1]), int32(at[2])
	air := servertest.BlockState(t, "minecraft:air")
	for dy := range int32(-2) + 5 {
		for _, dz := range []int32{0, 1} {
			if !srv.SetBlock(x, int32(y)+dy-2, z+dz, air) {
				t.Fatal("the fixture player's chunk was not loaded")
			}
		}
	}
	c.MarkLoaded()

	log := servertest.ItemID(t, "minecraft:oak_log")
	planks := servertest.ItemID(t, "minecraft:oak_planks")
	oneLog := protocol.ItemStack{ItemID: log, Count: 1}

	w := &servertest.WindowedClient{Client: c, WantBlockEntityType: -1}
	w.Window = 0
	w.States = map[int32]int32{0: 1}
	slots, ghost := w.PlaceRecipe(oakPlanksRecipe, w.Window, false)
	if ghost != nil {
		t.Error("a placement the inventory could pay was answered with the ghost recipe")
	}
	if got := slots[1]; !got.Equal(oneLog) {
		t.Errorf("grid cell 1 = %+v, want one oak log", got)
	}
	if got, ok := slots[0]; !ok {
		t.Error("the result slot was never corrected, want the four planks one log makes")
	} else if got.ItemID != planks || got.Count != 4 {
		t.Errorf("result slot = %+v, want four oak planks", got)
	}
	if got := slots[37]; got.ItemID != log || got.Count != 16 {
		t.Errorf("slot 37 = %+v, want the sixteen logs left of seventeen", got)
	}

	table := servertest.BlockState(t, "minecraft:crafting_table")
	if !srv.SetBlock(x, y, z+1, table) {
		t.Fatal("could not stand the crafting table")
	}
	w.UseBlock(x, y, z+1)
	w.ExpectContainerOpen(protocol.MenuCrafting, false, x, y, z)

	slots, ghost = w.PlaceRecipe(oakPlanksRecipe, w.Window, false)
	if ghost != nil {
		t.Error("a placement the inventory could pay was answered with the ghost recipe")
	}
	if got := slots[1]; !got.Equal(oneLog) {
		t.Errorf("grid cell 1 = %+v, want one oak log", got)
	}
	if got, ok := slots[0]; !ok {
		t.Error("the result slot was never corrected, want the four planks one log makes")
	} else if got.ItemID != planks || got.Count != 4 {
		t.Errorf("result slot = %+v, want four oak planks", got)
	}
	if got := slots[38]; got.ItemID != log || got.Count != 15 {
		t.Errorf("slot 38 = %+v, want fifteen oak logs", got)
	}
}

func TestARecipeThePlayerCannotCraftGetsTheGhostRecipe(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.SurvivalTestConfig())

	srv.GiveSlot("Testificate", 36, servertest.ItemStack(t, "minecraft:oak_planks", 3))

	slots, ghost := w.PlaceRecipe(craftingTableRecipe, w.Window, false)
	if ghost == nil {
		t.Fatal("a placement the inventory could not pay was not answered with the ghost recipe")
	}
	w.ExpectShapedPlanksGhost(ghost, w.Window)
	if len(slots) != 0 {
		t.Errorf("a ghosted placement also corrected slots %v, want the inventory left alone", slots)
	}

	w.Click(36, 0, protocol.ClickModePickup)
	w.SettleTrackingState()
	w.Click(1, 0, protocol.ClickModePickup)
	w.SettleTrackingState()

	slots, ghost = w.PlaceRecipe(craftingTableRecipe, w.Window, false)
	if ghost == nil {
		t.Fatal("a grid-held placement the inventory could not top up was not answered with the ghost recipe")
	}
	want := map[int16]protocol.ItemStack{
		0:  {}, // the result slot, refreshed over the emptied grid
		1:  {}, // the grid cell, emptied by the hand-back
		36: servertest.ItemStack(t, "minecraft:oak_planks", 3),
	}
	for slot, stack := range want {
		if got, ok := slots[slot]; !ok {
			t.Errorf("slot %d was never corrected, want %+v", slot, stack)
		} else if !got.Equal(stack) {
			t.Errorf("slot %d = %+v, want %+v", slot, got, stack)
		}
	}
}

func TestRecipeBookSettingsSurviveARejoin(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalTestConfig()
	cfg.LevelName = t.TempDir()
	_, connect := servertest.Start(t, cfg)

	c := connect().Join("Bookish")

	c.Send(protocol.IDPlayRecipeBookChangeSettings, func(b *protocol.Buffer) {
		b.PutVarInt(0) // crafting
		b.PutBool(true)
		b.PutBool(false)
	})
	c.Send(protocol.IDPlayRecipeBookChangeSettings, func(b *protocol.Buffer) {
		b.PutVarInt(1) // furnace
		b.PutBool(false)
		b.PutBool(true)
	})
	c.Disconnect()

	c = connect()
	c.Login("Bookish")
	c.Configure()
	var got [8]bool
	var read bool
	c.ReadJoin(func(packetID int32, data []byte) {
		if packetID != protocol.IDPlayRecipeBookSettings || read {
			return
		}
		read = true
		r := protocol.NewReader(data)
		for i := range got {
			got[i] = r.ReadBool()
		}
		if err := r.Err(); err != nil {
			t.Errorf("recipe book settings: %v", err)
		}
	})
	if !read {
		t.Fatal("the rejoin never carried the recipe book settings")
	}
	want := [8]bool{true, false, false, true, false, false, false, false}
	if got != want {
		t.Errorf("rejoined book settings = %v, want %v", got, want)
	}
	c.Disconnect()
}

type bookAdd struct {
	entries []bookAddEntry
	replace bool
}

type bookAddEntry struct {
	id    int32
	flags uint8
}

func readBookAdd(t *testing.T, data []byte) bookAdd {
	t.Helper()
	r := protocol.NewReader(data)
	add := bookAdd{}
	for range r.ReadVarInt() {
		var entry bookAddEntry
		entry.id = r.ReadVarInt()
		readBookDisplay(t, r)
		r.ReadVarInt() // the group
		r.ReadVarInt() // the category
		if r.ReadBool() {
			for range r.ReadVarInt() {
				readBookRequirements(t, r)
			}
		}
		entry.flags = r.ReadU8()
		add.entries = append(add.entries, entry)
	}
	add.replace = r.ReadBool()
	if err := r.Err(); err != nil {
		t.Fatalf("recipe book add: %v", err)
	}
	if got := r.Remaining(); got != 0 {
		t.Errorf("recipe book add has %d bytes left over", got)
	}
	return add
}

func readBookDisplay(t *testing.T, r *protocol.Reader) {
	t.Helper()
	switch r.ReadVarInt() {
	case 3: // stonecutter: input, result, station
		for range 3 {
			readBookSlotDisplay(t, r)
		}
		return
	case 4: // smithing: template, base, addition, result, station
		for range 5 {
			readBookSlotDisplay(t, r)
		}
		return
	case 2: // furnace: ingredient, fuel, result, station, duration, experience
		for range 4 {
			readBookSlotDisplay(t, r)
		}
		r.ReadVarInt()
		r.ReadF32()
		return
	case 1: // shaped; shapeless carries no dimensions
		r.ReadVarInt() // the width
		r.ReadVarInt() // the height
	}
	for range r.ReadVarInt() {
		readBookSlotDisplay(t, r)
	}
	readBookSlotDisplay(t, r) // the result
	readBookSlotDisplay(t, r) // the station
}

func readBookSlotDisplay(t *testing.T, r *protocol.Reader) {
	t.Helper()
	typ := r.ReadVarInt()
	switch typ {
	case 0: // a square the recipe leaves out
	case 1: // any fuel
	case 4: // one item
		r.ReadVarInt()
	case 5: // an item stack
		r.ReadVarInt()
		r.ReadVarInt()
		r.ReadVarInt() // no added components
		r.ReadVarInt() // none removed either
	case 8: // trim demo: base, material, pattern holder
		readBookSlotDisplay(t, r)
		readBookSlotDisplay(t, r)
		r.ReadVarInt()
	case 6: // a HolderSet: a tag or an item list
		if n := r.ReadVarInt(); n == 0 {
			r.ReadString(32767)
		} else {
			for range n - 1 {
				r.ReadVarInt()
			}
		}
	default:
		t.Fatalf("recipe book slot display type %d, none the server writes", typ)
	}
}

func readBookRequirements(t *testing.T, r *protocol.Reader) {
	t.Helper()
	set := r.ReadVarInt()
	if set == 0 {
		r.ReadString(32767)
		return
	}
	for range set - 1 {
		r.ReadVarInt()
	}
}

func bookAddIDs(adds []bookAdd) map[int32]bool {
	ids := map[int32]bool{}
	for _, add := range adds {
		for _, entry := range add.entries {
			ids[entry.id] = true
		}
	}
	return ids
}

func bookAddNames(t *testing.T, ids map[int32]bool) []string {
	t.Helper()
	names := make([]string, 0, len(ids))
	for id := range ids {
		if display := registry.CraftingDisplayOf(id); display != nil {
			names = append(names, display.Name)
		} else {
			names = append(names, fmt.Sprintf("display_%d", id))
		}
	}
	slices.Sort(names)
	return names
}

func bookAddOfNames(t *testing.T, names ...string) map[int32]bool {
	t.Helper()
	ids := make(map[int32]bool, len(names))
	for _, name := range names {
		display := registry.CraftingDisplayOfName(name)
		if display == nil {
			t.Fatalf("the display table carries no %s", name)
		}
		ids[display.ID] = true
	}
	return ids
}

func collectBookAdds(c *servertest.Client, srv *server.Server, n uint64) (adds []bookAdd, arrived bool) {
	c.T.Helper()
	c.PumpTicks(srv, n, func(id int32, data []byte) bool {
		if id == protocol.IDPlayRecipeBookAdd {
			adds = append(adds, readBookAdd(c.T, data))
		}
		return false
	})
	return adds, len(adds) > 0
}

var planksUnlockedRecipes = []string{
	"minecraft:barrel",
	"minecraft:oak_button",
	"minecraft:oak_door",
	"minecraft:oak_fence",
	"minecraft:oak_fence_gate",
	"minecraft:oak_pressure_plate",
	"minecraft:oak_sign",
	"minecraft:oak_slab",
	"minecraft:oak_stairs",
	"minecraft:oak_trapdoor",
	"minecraft:stick",
}

var boatRecipes = []string{
	"minecraft:acacia_boat",
	"minecraft:bamboo_raft",
	"minecraft:birch_boat",
	"minecraft:cherry_boat",
	"minecraft:dark_oak_boat",
	"minecraft:jungle_boat",
	"minecraft:mangrove_boat",
	"minecraft:oak_boat",
	"minecraft:pale_oak_boat",
	"minecraft:poplar_boat",
	"minecraft:spruce_boat",
}

func TestIngredientsUnlockTheirRecipes(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.SurvivalTestConfig())

	c := connect()
	c.Login("Planker")
	c.WatchBook = true
	c.Configure()
	c.EnterWorld("Planker")

	srv.GiveSlot("Planker", 36, servertest.ItemStack(t, "minecraft:oak_planks", 4))

	adds, arrived := collectBookAdds(c, srv, 2)
	if !arrived {
		t.Fatal("the planks unlocked no recipe within two ticks")
	}
	for _, add := range adds {
		if add.replace {
			t.Error("a grant arriving during play replaced the book, want it to add to it")
		}
		for _, entry := range add.entries {
			if entry.flags != 0x03 {
				t.Errorf("recipe %s arrived with flags %#02x, want notified and highlighted as new",
					registry.CraftingDisplayOf(entry.id).Name, entry.flags)
			}
		}
	}
	got, want := bookAddIDs(adds), bookAddOfNames(t, planksUnlockedRecipes...)
	if !maps.Equal(got, want) {
		t.Errorf("the planks unlocked {%s}, want exactly {%s}",
			bookAddNames(t, got), bookAddNames(t, want))
	}
	c.Disconnect()
}

func TestUnlockedRecipesSurviveARejoin(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalTestConfig()
	cfg.LevelName = t.TempDir()
	srv, connect := servertest.Start(t, cfg)

	c := connect()
	c.Login("Planker")
	c.WatchBook = true
	c.Configure()
	c.EnterWorld("Planker")

	srv.GiveSlot("Planker", 36, servertest.ItemStack(t, "minecraft:oak_planks", 4))
	if _, arrived := collectBookAdds(c, srv, 2); !arrived {
		t.Fatal("the planks unlocked no recipe within two ticks")
	}
	c.Disconnect()

	c = connect()
	c.Login("Planker")
	c.WatchBook = true
	c.Configure()
	var joined []bookAdd
	c.ReadJoin(func(packetID int32, data []byte) {
		if packetID == protocol.IDPlayRecipeBookAdd {
			joined = append(joined, readBookAdd(c.T, data))
		}
	})
	if len(joined) != 1 {
		t.Fatalf("the join carried %d recipe book adds, want the one of the join", len(joined))
	}
	if !joined[0].replace {
		t.Error("the join's recipe book add did not replace the client's book")
	}
	kept := append(slices.Clone(planksUnlockedRecipes), "minecraft:crafting_table")
	got, want := bookAddIDs(joined), bookAddOfNames(t, kept...)
	if !maps.Equal(got, want) {
		t.Errorf("the rejoined book holds {%s}, want the same set as before plus the craft table", bookAddNames(t, got))
	}
	for _, entry := range joined[0].entries {
		if entry.flags != 0x02 {
			t.Errorf("the rejoined entry %s carries flags %#02x, want the never-looked-at highlight alone",
				registry.CraftingDisplayOf(entry.id).Name, entry.flags)
		}
	}
	c.MarkLoaded()

	if adds, arrived := collectBookAdds(c, srv, 3); arrived {
		t.Errorf("the rejoined player was granted %s again, want no new grant", bookAddNames(t, bookAddIDs(adds)))
	}
	c.Disconnect()
}

func TestStandingInWaterUnlocksTheBoats(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.SurvivalTestConfig())

	c := connect()
	c.Login("Wader")
	c.WatchBook = true
	c.Configure()
	c.EnterWorld("Wader")

	pos := srv.PlayerPosition("Wader")
	if !srv.SetBlock(int32(pos.X), int32(pos.Y), int32(pos.Z), servertest.BlockState(t, "minecraft:water")) {
		t.Fatal("the player's own cell could not be made water")
	}

	adds, arrived := collectBookAdds(c, srv, 2)
	if !arrived {
		t.Fatal("standing in water unlocked no recipe within two ticks")
	}
	got, want := bookAddIDs(adds), bookAddOfNames(t, boatRecipes...)
	if !maps.Equal(got, want) {
		t.Errorf("standing in water unlocked {%s}, want the eleven boats", bookAddNames(t, got))
	}
	c.Disconnect()
}

func TestLimitedCraftingRequiresUnlockedRecipes(t *testing.T) {
	for _, table := range []bool{false, true} {
		t.Run(fmt.Sprintf("table=%t", table), func(t *testing.T) {
			t.Parallel()
			srv, w := servertest.OpenWindowedOps(t, servertest.SurvivalTestConfig())
			if table {
				srv.GiveSlot("Testificate", 36, servertest.ItemStack(t, "minecraft:crafting_table", 1))
				w.PlaceBlock(4, 63, 0, protocol.FaceTop)
				w.ExpectBlockAck()
				w.UseBlock(4, 64, 0)
				w.ExpectContainerOpen(protocol.MenuCrafting, false, 0, 0, 0)
			}
			servertest.HoldTicks(t, srv)
			log := servertest.ItemStack(t, "minecraft:oak_log", 1)
			planks := servertest.ItemStack(t, "minecraft:oak_planks", 4)
			w.ChatCommand("gamerule limited_crafting true")
			expectLimitedCraftingResult(w, protocol.ItemStack{})
			srv.GiveSlot("Testificate", 9, log)
			w.SettleTrackingState()
			from := int16(9)
			if table {
				from = 10
			}
			w.Click(from, 0, protocol.ClickModePickup)
			w.ExpectClickResult(nil, log)
			w.Click(1, 0, protocol.ClickModePickup)
			w.ExpectClickResult(map[int16]protocol.ItemStack{0: {}, 1: log}, protocol.ItemStack{})

			for _, mode := range []int32{protocol.ClickModePickup, protocol.ClickModeQuickMove, protocol.ClickModeSwap, protocol.ClickModeThrow} {
				w.Click(0, 0, mode)
				w.ExpectClickResult(nil, protocol.ItemStack{})
			}
			if !table {
				w.ChatCommand("item replace entity @s player.crafting.0 with minecraft:oak_log")
				expectLimitedCraftingResult(w, protocol.ItemStack{})
			}

			w.ClickWithState(0, 0, protocol.ClickModePickup, -1)
			response := w.CollectClickResponse()
			if len(response.Contents) != 1 || !response.Contents[0].Slots[0].Empty() || !response.Contents[0].Slots[1].Equal(log) {
				t.Fatalf("locked grid resync = %+v", response)
			}

			w.ChatCommand("gamerule limited_crafting false")
			expectLimitedCraftingResult(w, planks)
			w.ChatCommand("gamerule limited_crafting true")
			expectLimitedCraftingResult(w, protocol.ItemStack{})
			w.ChatCommand("recipe give @s minecraft:oak_planks")
			expectLimitedCraftingResult(w, planks)
			w.ChatCommand("recipe take @s minecraft:oak_planks")
			expectLimitedCraftingResult(w, protocol.ItemStack{})
			w.ChatCommand("recipe give @s minecraft:oak_planks")
			expectLimitedCraftingResult(w, planks)
			w.Click(0, 0, protocol.ClickModePickup)
			w.ExpectClickResult(map[int16]protocol.ItemStack{0: {}, 1: {}}, planks)
		})
	}
}

func expectLimitedCraftingResult(w *servertest.WindowedClient, want protocol.ItemStack) {
	w.T.Helper()
	for _, correction := range w.CollectContainerSlots() {
		if correction.Window == w.Window && correction.Slot == 0 {
			if !correction.Stack.Equal(want) {
				w.T.Errorf("result = %+v, want %+v", correction.Stack, want)
			}
			return
		}
	}
	w.T.Fatal("crafting result was not refreshed")
}
