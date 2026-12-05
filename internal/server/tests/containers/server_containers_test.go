package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/console"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func TestCraftingTableMakesSticksAndAPickaxe(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:crafting_table", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()

	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpen(protocol.MenuCrafting, false, 0, 0, 0)

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:oak_planks", 64))
	w.SetCreativeSlot(37, servertest.ItemStack(t, "minecraft:iron_ingot", 64))

	w.Click(37, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		37: protocol.ItemStack{},
	}, servertest.ItemStack(t, "minecraft:oak_planks", 64))

	w.Click(1, 1, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		1: servertest.ItemStack(t, "minecraft:oak_planks", 1),
		0: servertest.ItemStack(t, "minecraft:oak_button", 1),
	}, servertest.ItemStack(t, "minecraft:oak_planks", 63))

	w.Click(4, 1, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		4: servertest.ItemStack(t, "minecraft:oak_planks", 1),
		0: servertest.ItemStack(t, "minecraft:stick", 4),
	}, servertest.ItemStack(t, "minecraft:oak_planks", 62))

	w.Click(37, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		37: servertest.ItemStack(t, "minecraft:oak_planks", 62),
	}, protocol.ItemStack{})

	w.Click(0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{1: {}, 4: {}, 0: {}},
		servertest.ItemStack(t, "minecraft:stick", 4))

	w.Click(5, 1, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		5: servertest.ItemStack(t, "minecraft:stick", 1),
		0: protocol.ItemStack{},
	}, servertest.ItemStack(t, "minecraft:stick", 3))

	w.Click(8, 1, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		8: servertest.ItemStack(t, "minecraft:stick", 1),
		0: protocol.ItemStack{},
	}, servertest.ItemStack(t, "minecraft:stick", 2))

	w.Click(20, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		20: servertest.ItemStack(t, "minecraft:stick", 2),
	}, protocol.ItemStack{})

	w.Click(38, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		38: protocol.ItemStack{},
	}, servertest.ItemStack(t, "minecraft:iron_ingot", 64))

	w.Click(1, 1, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		1: servertest.ItemStack(t, "minecraft:iron_ingot", 1),
		0: protocol.ItemStack{},
	}, servertest.ItemStack(t, "minecraft:iron_ingot", 63))

	w.Click(2, 1, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		2: servertest.ItemStack(t, "minecraft:iron_ingot", 1),
		0: servertest.ItemStack(t, "minecraft:iron_hoe", 1),
	}, servertest.ItemStack(t, "minecraft:iron_ingot", 62))

	w.Click(3, 1, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		3: servertest.ItemStack(t, "minecraft:iron_ingot", 1),
		0: servertest.ItemStack(t, "minecraft:iron_pickaxe", 1),
	}, servertest.ItemStack(t, "minecraft:iron_ingot", 61))

	w.Click(38, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		38: servertest.ItemStack(t, "minecraft:iron_ingot", 61),
	}, protocol.ItemStack{})

	w.Click(0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		1: {}, 2: {}, 3: {}, 5: {}, 8: {}, 0: {},
	}, servertest.ItemStack(t, "minecraft:iron_pickaxe", 1))

	w.CloseWindow()
	w.ExpectWindowZero()
	want := map[int]protocol.ItemStack{
		36: servertest.ItemStack(t, "minecraft:oak_planks", 62),
		37: servertest.ItemStack(t, "minecraft:iron_ingot", 61),
		38: servertest.ItemStack(t, "minecraft:iron_pickaxe", 1),
		19: servertest.ItemStack(t, "minecraft:stick", 2),
	}
	for slot, stack := range want {
		if got := srv.InventorySlot("Testificate", slot); !got.Equal(stack) {
			w.T.Errorf("after close, slot %d = %+v, want %+v", slot, got, stack)
		}
	}
}

func TestAChestKeepsWhatItTookInAcrossASave(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		item  string
		block int32
		own   bool
		backX int32
	}{
		{"chest", "minecraft:chest", protocol.BlockChest, true, 4},
		{"ender chest", "minecraft:ender_chest", protocol.BlockEnderChest, false, 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := servertest.BlockTestConfig()
			cfg.LevelName = t.TempDir()
			srv, w := servertest.OpenWindowed(t, cfg)

			w.SetCreativeSlot(36, servertest.ItemStack(t, tc.item, 1))
			w.PlaceBlock(4, 63, 0, protocol.FaceTop)
			w.ExpectBlockAck()

			w.UseBlock(4, 64, 0)
			slots := w.ExpectContainerOpen(protocol.MenuGeneric9x3, tc.own, 4, 64, 0)
			if len(slots) != 27+36 {
				w.T.Errorf("the window has %d slots, want its 27 and the player's 36", len(slots))
			}
			if tc.own {
				for i, stack := range slots[:27] {
					if !stack.Empty() {
						w.T.Errorf("chest slot %d = %+v, want nothing in it yet", i, stack)
					}
				}
				w.ExpectLid(4, 64, 0, 1)
			}

			diamonds := servertest.ItemStack(t, "minecraft:diamond", 64)
			w.SetCreativeSlot(36, diamonds)
			w.Click(54, 0, protocol.ClickModePickup)
			w.ExpectClickResult(map[int16]protocol.ItemStack{54: {}}, diamonds)
			w.Click(0, 0, protocol.ClickModePickup)
			w.ExpectClickResult(map[int16]protocol.ItemStack{0: diamonds}, protocol.ItemStack{})

			w.CloseWindow()
			w.ExpectWindowZero()
			if got := srv.InventorySlot("Testificate", 36); !got.Empty() {
				w.T.Errorf("after the close, hotbar slot 0 = %+v, want it empty", got)
			}
			if tc.own {
				w.ExpectLid(4, 64, 0, 0)
				if got := srv.InventoryAt(4, 64, 0); len(got) == 0 || !got[0].Equal(diamonds) {
					t.Errorf("the chest holds %+v, want the diamonds in slot 0", got)
				}
			}

			w.Disconnect()
			srv.Shutdown()

			_, back := servertest.OpenWindowed(t, cfg)
			if !tc.own {
				back.SetCreativeSlot(36, servertest.ItemStack(t, tc.item, 1))
				back.MoveToGround(6.5, 64, 0.5, true)
				back.PlaceBlock(tc.backX, 63, 0, protocol.FaceTop)
				back.ExpectBlockAck()
			}
			back.UseBlock(tc.backX, 64, 0)
			slots = back.ExpectContainerOpen(protocol.MenuGeneric9x3, tc.own, tc.backX, 64, 0)
			if got := slots[0]; !got.Equal(diamonds) {
				back.T.Errorf("after the load, slot 0 = %+v, want the diamonds", got)
			}
			back.ExpectLidOf(tc.backX, 64, 0, 1, tc.block)
		})
	}
}

func TestTwoPlayersSeeEachOthersChestChanges(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())

	alice := servertest.WindowedOf(t, "Alice", connect())
	alice.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:chest", 1))
	alice.PlaceBlock(4, 63, 0, protocol.FaceTop)
	alice.ExpectBlockAck()

	bob := servertest.WindowedOf(t, "Bob", connect())
	alice.UseBlock(4, 64, 0)
	alice.ExpectContainerOpen(protocol.MenuGeneric9x3, true, 4, 64, 0)
	alice.ExpectLid(4, 64, 0, 1)
	bob.UseBlock(4, 64, 0)
	bob.ExpectContainerOpen(protocol.MenuGeneric9x3, true, 4, 64, 0)
	alice.ExpectLid(4, 64, 0, 2)
	bob.ExpectLid(4, 64, 0, 1)
	bob.ExpectLid(4, 64, 0, 2)

	diamonds := servertest.ItemStack(t, "minecraft:diamond", 13)
	alice.SetCreativeSlot(36, diamonds)
	alice.Click(54, 0, protocol.ClickModePickup)
	alice.ExpectClickResult(map[int16]protocol.ItemStack{54: {}}, diamonds)
	alice.Click(7, 0, protocol.ClickModePickup)
	alice.ExpectClickResult(map[int16]protocol.ItemStack{7: diamonds}, protocol.ItemStack{})
	bob.AwaitWindowSlot(7, diamonds)

	if got := srv.InventoryAt(4, 64, 0); len(got) == 0 || !got[7].Equal(diamonds) {
		t.Errorf("the shared chest holds %+v in slot 7, want the diamonds", got)
	}

	bob.CloseWindow()
	bob.ExpectWindowZero()
	alice.ExpectLid(4, 64, 0, 1)
	bob.ExpectLid(4, 64, 0, 1)
	alice.CloseWindow()
	alice.ExpectWindowZero()
	alice.ExpectLid(4, 64, 0, 0)
	bob.ExpectLid(4, 64, 0, 0)
}

func TestClickModesOnAnOpenChest(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:chest", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpen(protocol.MenuGeneric9x3, true, 4, 64, 0)

	diamonds := servertest.ItemStack(t, "minecraft:diamond", 13)
	w.SetCreativeSlot(36, diamonds)
	w.Click(54, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{54: {}}, diamonds)
	w.Click(0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{0: diamonds}, protocol.ItemStack{})

	w.Click(0, 0, protocol.ClickModeQuickMove)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		0:  protocol.ItemStack{},
		62: diamonds,
	}, protocol.ItemStack{})

	apples := servertest.ItemStack(t, "minecraft:apple", 10)
	coal := servertest.ItemStack(t, "minecraft:coal", 7)
	w.SetCreativeSlot(36, apples)
	w.Click(54, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{54: {}}, apples)
	w.Click(5, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{5: apples}, protocol.ItemStack{})
	w.SetCreativeSlot(37, coal)
	w.Click(5, 1, protocol.ClickModeSwap)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		5:  coal,
		55: apples,
	}, protocol.ItemStack{})

	sticks64 := servertest.ItemStack(t, "minecraft:stick", 64)
	sticks32 := servertest.ItemStack(t, "minecraft:stick", 32)
	w.SetCreativeSlot(38, sticks64)
	w.Click(56, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{56: {}}, sticks64)
	w.Click(-999, 0, protocol.ClickModeDrag)
	w.Drain()
	w.Click(10, 1, protocol.ClickModeDrag)
	w.Drain()
	w.Click(11, 1, protocol.ClickModeDrag)
	w.Drain()
	w.Click(-999, 2, protocol.ClickModeDrag)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		10: sticks32,
		11: sticks32,
	}, protocol.ItemStack{})

	w.Click(10, 2, protocol.ClickModeClone)
	w.ExpectClickResult(map[int16]protocol.ItemStack{}, sticks64)

	w.Click(10, 0, protocol.ClickModeThrow)
	w.ExpectClickResult(nil, sticks64)

	w.Click(12, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{12: sticks64}, protocol.ItemStack{})

	w.Click(10, 0, protocol.ClickModeThrow)
	w.AwaitWindowSlot(10, servertest.ItemStack(t, "minecraft:stick", 31))
	w.AwaitCursorItem(protocol.ItemStack{})
	w.ExpectDrop(servertest.ItemStack(t, "minecraft:stick", 1))

	contents := srv.InventoryAt(4, 64, 0)
	if got := contents[5]; !got.Equal(coal) {
		t.Errorf("chest slot 5 = %+v, want the coal", got)
	}
	if got := contents[10]; !got.Equal(servertest.ItemStack(t, "minecraft:stick", 31)) {
		t.Errorf("chest slot 10 = %+v, want the 31 sticks", got)
	}
	if got := contents[11]; !got.Equal(sticks32) {
		t.Errorf("chest slot 11 = %+v, want the 32 sticks", got)
	}
}

func TestClickOutsideAWindowDropsTheCarriedStack(t *testing.T) {
	t.Parallel()
	_, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:crafting_table", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpen(protocol.MenuCrafting, false, 0, 0, 0)

	sticks := servertest.ItemStack(t, "minecraft:stick", 5)
	w.SetCreativeSlot(36, sticks)
	w.Click(37, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{37: {}}, sticks)

	w.Click(-999, 0, protocol.ClickModePickup)
	w.ExpectClickResult(nil, protocol.ItemStack{})
	w.ExpectDrop(sticks)

	w.SetCreativeSlot(36, sticks)
	w.Click(37, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{37: {}}, sticks)
	w.Click(-999, 1, protocol.ClickModePickup)
	w.ExpectClickResult(nil, servertest.ItemStack(t, "minecraft:stick", 4))
	w.ExpectDrop(servertest.ItemStack(t, "minecraft:stick", 1))
}

func TestBreakingAChestSpillsWhatItHeld(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:chest", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpen(protocol.MenuGeneric9x3, true, 4, 64, 0)
	diamonds := servertest.ItemStack(t, "minecraft:diamond", 17)
	w.SetCreativeSlot(36, diamonds)
	w.Click(54, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{54: {}}, diamonds)
	w.Click(0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{0: diamonds}, protocol.ItemStack{})
	w.CloseWindow()
	w.ExpectWindowZero()

	srv.DropSeed(1)
	w.BreakBlock(4, 64, 0)
	w.ExpectDrop(diamonds)

	if got := srv.InventoryAt(4, 64, 0); got != nil {
		t.Errorf("the broken chest still holds %+v", got)
	}

	w.UseBlock(4, 64, 0)
	w.SettleAndCollect(func(id int32, _ []byte) {
		if id == protocol.IDPlayOpenScreen {
			w.T.Error("a right-click where the chest was opened a window")
		}
	})
}

func pingNow(c *servertest.Client, tick int32) {
	if tick%100 == 0 {
		c.Send(protocol.IDPlayPingRequest, func(b *protocol.Buffer) { b.PutI64(int64(tick)) })
	}
}

func TestFurnaceSmeltsRawIronOnTheTick(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:furnace", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.ExpectBlockAck()
	w.UseBlock(4, 64, 0)
	slots := w.ExpectContainerOpen(protocol.MenuFurnace, true, 4, 64, 0)
	if len(slots) != 3+36 {
		w.T.Errorf("the furnace window has %d slots, want its 3 and the player's 36", len(slots))
	}
	for _, property := range []int32{
		protocol.FurnacePropertyFuelLeft,
		protocol.FurnacePropertyFuelTotal,
		protocol.FurnacePropertyProgress,
		protocol.FurnacePropertyProgressTotal,
	} {
		w.AwaitWindowProperty(property, 0)
	}

	srv.StopTick()

	rawIron := servertest.ItemStack(t, "minecraft:raw_iron", 1)
	ingot := servertest.ItemStack(t, "minecraft:iron_ingot", 1)
	w.SetCreativeSlot(36, rawIron)
	w.SetCreativeSlot(37, servertest.ItemStack(t, "minecraft:coal", 1))
	w.Click(30, 0, protocol.ClickModeQuickMove)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		0:  rawIron,
		30: protocol.ItemStack{},
	}, protocol.ItemStack{})
	w.Click(31, 0, protocol.ClickModeQuickMove)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		1:  servertest.ItemStack(t, "minecraft:coal", 1),
		31: protocol.ItemStack{},
	}, protocol.ItemStack{})

	srv.TickBlockEntities()
	w.AwaitWindowSlot(0, rawIron)
	w.AwaitWindowSlot(1, protocol.ItemStack{})
	w.AwaitWindowSlot(2, protocol.ItemStack{})
	w.AwaitWindowProperty(protocol.FurnacePropertyFuelLeft, 1600)
	w.AwaitWindowProperty(protocol.FurnacePropertyFuelTotal, 1600)
	w.AwaitWindowProperty(protocol.FurnacePropertyProgress, 1)
	w.AwaitWindowProperty(protocol.FurnacePropertyProgressTotal, 200)
	if lit, ok := furnaceLit(srv, 4, 64, 0); !ok {
		t.Fatal("the furnace block went missing")
	} else if !lit {
		t.Error("the furnace block did not light")
	}

	for tick := int32(2); tick <= 199; tick++ {
		srv.TickBlockEntities()
		pingNow(w.Client, tick)
		w.AwaitWindowProperty(protocol.FurnacePropertyProgress, tick)
	}

	srv.TickBlockEntities()
	w.AwaitWindowSlot(0, protocol.ItemStack{})
	w.AwaitWindowSlot(1, protocol.ItemStack{})
	w.AwaitWindowSlot(2, ingot)
	w.AwaitWindowProperty(protocol.FurnacePropertyProgress, 0)
	if spent, total, lit, litTotal, ok := srv.FurnaceAt(4, 64, 0); !ok {
		t.Fatal("the furnace's block entity went missing")
	} else if spent != 0 || total != 200 {
		t.Errorf("the smelt finished at (%d of %d)", spent, total)
	} else if lit != 1600-199 {
		t.Errorf("after the smelt, %d of the coal's %d ticks are left", lit, litTotal)
	}

	w.Click(2, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{2: protocol.ItemStack{}}, ingot)

	for tick := int32(201); tick <= 1601; tick++ {
		srv.TickBlockEntities()
		pingNow(w.Client, tick)
		w.AwaitWindowProperty(protocol.FurnacePropertyFuelLeft, 1600-(tick-1))
	}
	for range 10 {
		srv.TickBlockEntities()
	}
	if lit, ok := furnaceLit(srv, 4, 64, 0); !ok {
		t.Fatal("the furnace block went missing")
	} else if lit {
		t.Error("the furnace is still lit after its coal burned out")
	}
	if _, _, lit, _, ok := srv.FurnaceAt(4, 64, 0); !ok {
		t.Fatal("the furnace's block entity went missing")
	} else if lit != 0 {
		t.Errorf("%d ticks of fuel claim to remain", lit)
	}
}

func furnaceLit(srv *server.Server, x, y, z int32) (lit bool, ok bool) {
	state := srv.BlockAt(x, y, z)
	name, props, known := registry.BlockStateName(state)
	if !known || name != "minecraft:furnace" {
		return false, false
	}
	return registry.ParseStateProps(props)["lit"] == "true", true
}

func TestAnAnvilMendsARenamedSwordAndChargesForIt(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.SurvivalTestConfig())

	if slots := w.OpenAnvil(srv); len(slots) != 39 {
		t.Errorf("the anvil window has %d slots, want its 3 and the player's 36", len(slots))
	}

	srv.SetExperienceLevels("Testificate", 10)

	sword := servertest.ItemStack(t, "minecraft:diamond_sword", 1)
	sword.Damage = 780
	srv.GiveSlot("Testificate", player.HotbarSlot, sword)
	w.Drain()
	w.Click(30, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{30: {}}, sword)
	w.Click(0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{0: sword}, protocol.ItemStack{})

	diamond := servertest.ItemStack(t, "minecraft:diamond", 1)
	srv.GiveSlot("Testificate", player.HotbarSlot, diamond)
	w.Drain()
	w.Click(30, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{30: {}}, diamond)
	w.Click(1, 0, protocol.ClickModePickup)
	mended := sword
	mended.Damage = 390
	mended.RepairCost = 1
	w.ExpectClickResult(map[int16]protocol.ItemStack{1: diamond, 2: mended}, protocol.ItemStack{})
	if got := w.Props[server.AnvilCostProperty]; got != 1 {
		t.Errorf("the mending's cost = %d, want 1", got)
	}

	renamed := mended
	name := protocol.Text{Text: "Sharp Sword"}
	renamed.CustomName = &name
	w.RenameInAnvil("Sharp Sword", renamed, 2)

	w.Click(2, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		0: protocol.ItemStack{},
		1: protocol.ItemStack{},
		2: protocol.ItemStack{},
	}, renamed)
	if got := srv.ExperienceLevels("Testificate"); got != 8 {
		t.Errorf("levels after the take = %d, want 8", got)
	}
	if got := w.Props[server.AnvilCostProperty]; got != 0 {
		t.Errorf("the cost after the take = %d, want 0", got)
	}
	if !slices.Contains(w.Events, protocol.WorldEventAnvilUse) {
		t.Errorf("no anvil use event played; the events were %v", w.Events)
	}
}

func namedDirt(t *testing.T, name string, count int32) protocol.ItemStack {
	t.Helper()
	stack := servertest.ItemStack(t, "minecraft:dirt", count)
	text := protocol.Text{Text: name}
	stack.CustomName = &text
	return stack
}

func anvilWithNamedCursor(t *testing.T, count int32) (*server.Server, *servertest.WindowedClient) {
	t.Helper()
	srv, w := servertest.OpenWindowed(t, servertest.SurvivalTestConfig())
	w.OpenAnvil(srv)
	srv.SetExperienceLevels("Testificate", 10)

	srv.GiveSlot("Testificate", player.HotbarSlot, servertest.ItemStack(t, "minecraft:dirt", count))
	w.Drain()
	w.Click(30, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{30: {}}, servertest.ItemStack(t, "minecraft:dirt", count))
	w.Click(0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{0: servertest.ItemStack(t, "minecraft:dirt", count)}, protocol.ItemStack{})
	w.RenameInAnvil("Foo", namedDirt(t, "Foo", count), 1)
	w.Click(2, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{0: {}, 1: {}, 2: {}}, namedDirt(t, "Foo", count))
	if got := srv.ExperienceLevels("Testificate"); got != 9 {
		t.Errorf("levels after the build take = %d, want 9", got)
	}

	srv.GiveSlot("Testificate", player.HotbarSlot, servertest.ItemStack(t, "minecraft:dirt", 1))
	w.Drain()
	w.Click(0, 0, protocol.ClickModeSwap)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		30: {},
		0:  servertest.ItemStack(t, "minecraft:dirt", 1),
		2:  namedDirt(t, "Foo", 1),
	}, namedDirt(t, "Foo", count))
	return srv, w
}

func TestAShiftClickFeedsAnAnvilsInputs(t *testing.T) {
	t.Parallel()

	book := servertest.ItemStack(t, "minecraft:enchanted_book", 1)
	book.StoredEnchantments = map[int32]int32{servertest.SharpnessID(t): 1}

	t.Run("the first input", func(t *testing.T) {
		t.Parallel()
		srv, w := servertest.OpenWindowed(t, servertest.SurvivalTestConfig())

		w.OpenAnvil(srv)
		srv.GiveSlot("Testificate", player.HotbarSlot, book)
		w.Drain()
		w.Click(30, 0, protocol.ClickModeQuickMove)
		w.ExpectClickResult(map[int16]protocol.ItemStack{
			30: {},
			0:  book,
		}, protocol.ItemStack{})
	})

	t.Run("the second", func(t *testing.T) {
		t.Parallel()
		srv, w := servertest.OpenWindowed(t, servertest.SurvivalTestConfig())

		w.OpenAnvil(srv)

		sword := servertest.ItemStack(t, "minecraft:diamond_sword", 1)
		srv.GiveSlot("Testificate", player.HotbarSlot, sword)
		w.Drain()
		w.Click(30, 0, protocol.ClickModePickup)
		w.ExpectClickResult(map[int16]protocol.ItemStack{30: {}}, sword)
		w.Click(0, 0, protocol.ClickModePickup)
		w.ExpectClickResult(map[int16]protocol.ItemStack{0: sword}, protocol.ItemStack{})

		srv.GiveSlot("Testificate", player.HotbarSlot, book)
		w.Drain()
		w.Click(30, 0, protocol.ClickModeQuickMove)
		enchanted := sword
		enchanted.Enchantments = map[int32]int32{servertest.SharpnessID(t): 1}
		enchanted.RepairCost = 1
		w.ExpectClickResult(map[int16]protocol.ItemStack{
			30: {},
			1:  book,
			2:  enchanted,
		}, protocol.ItemStack{})
		if got := w.Props[server.AnvilCostProperty]; got != 1 {
			t.Errorf("the cost after the shift = %d, want 1", got)
		}
	})
}

var containerNoise = servertest.Background.Or(servertest.ChunkStream).Or(servertest.BlockChanges).With(
	protocol.IDPlayAckBlockChange, protocol.IDPlaySoundEffect, protocol.IDPlaySyncPosition)

func awaitWindowClosed(w *servertest.WindowedClient, srv *server.Server, ticks int, handedBack protocol.ItemStack) {
	w.T.Helper()
	closed := false
	var hotbar1 *protocol.ItemStack
	done := w.ReadTicks(srv, ticks, func(id int32, data []byte) bool {
		if w.Record(id, data) {
			return false
		}
		if containerNoise.Has(id) {
			return false
		}
		switch id {
		case protocol.IDPlayContainerSlot:
			r := protocol.NewReader(data)
			if window := r.ReadVarInt(); window != 0 {
				return false
			}
			w.TrackState(0, r.ReadVarInt())
			if slot := r.ReadI16(); slot == 37 {
				stack, _ := r.ReadSlot()
				hotbar1 = &stack
			}
		case protocol.IDPlayCloseContainer:
			if got := protocol.NewReader(data).ReadVarInt(); got != w.Window {
				w.T.Errorf("close container for window %d, want %d", got, w.Window)
			}
			closed = true
		default:
			w.T.Fatalf("unexpected packet 0x%02X while waiting for the window to close", id)
		}
		return closed && (handedBack.Empty() || hotbar1 != nil)
	})
	switch {
	case !closed:
		w.T.Fatalf("the window was not closed within %d ticks", ticks)
	case !done:
		w.T.Errorf("no window slot took the handed-back %+v", handedBack)
	case hotbar1 != nil && !hotbar1.Equal(handedBack):
		w.T.Errorf("after the close, hotbar slot 1 = %+v, want what the cursor handed back", *hotbar1)
	}
}

func TestATeleportedPlayerHasTheirWindowClosed(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	w.OpenHopper()

	sticks := servertest.ItemStack(t, "minecraft:stick", 7)
	w.SetCreativeSlot(37, sticks)
	w.Click(33, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{33: {}}, sticks)

	console.New(strings.NewReader("tp Testificate 32 64 0\n"), io.Discard, io.Discard, srv).Serve()

	awaitWindowClosed(w, srv, 20, sticks)
}

func TestAContainerGoneFromUnderAWindowClosesIt(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())

	w.OpenHopper()

	sticks := servertest.ItemStack(t, "minecraft:stick", 3)
	w.SetCreativeSlot(37, sticks)
	w.Click(33, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{33: {}}, sticks)

	console.New(strings.NewReader("setblock 4 64 0 minecraft:stone\n"), io.Discard, io.Discard, srv).Serve()

	awaitWindowClosed(w, srv, 20, sticks)
}
