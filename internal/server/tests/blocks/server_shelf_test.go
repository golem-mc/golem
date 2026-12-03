package blocks

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// The shelf's powered state: POWERED follows the neighbour signal, a rise
// sounding activate and a fall sounding deactivate; the placement reads the
// power at the cell. A rise links the powered shelves beside it into a side
// chain at most three long — part left, center or right naming the chain end
// the shelf is — and a fall or a removal unlinks. A click on the front swaps
// a whole held stack with one cell, or, when powered, the chain's cells with
// the hotbar.
// vanilla: ShelfBlock.neighborChanged, ShelfBlock.getStateForPlacement

// expectShelfSound fails unless the shelf's given sound plays to the client
// at the block, in the block category at volume and pitch one.
func expectShelfSound(t *testing.T, c *servertest.Client, sound string, x, y, z int32) {
	t.Helper()
	soundID, ok := registry.SoundEventID(sound)
	if !ok {
		t.Fatalf("the sound registry has no %s", sound)
	}
	if !c.Pump(servertest.ExpectTimeout, nil, func(id int32, data []byte) bool {
		if id != protocol.IDPlaySoundEffect {
			return false
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != soundID+1 || r.ReadVarInt() != protocol.SoundCategoryBlock {
			return false
		}
		if r.ReadI32() != x*8+4 || r.ReadI32() != y*8+4 || r.ReadI32() != z*8+4 {
			return false
		}
		volume, pitch := r.ReadF32(), r.ReadF32()
		return volume == 1 && pitch == 1
	}) {
		t.Fatalf("the shelf's %s never played", sound)
	}
}

// TestAShelfPowersUpWhenARedstoneBlockLandsBesideIt is the rising edge: the
// block set beside an unpowered shelf turns it powered with the activate
// sound. The /setblock that stood the shelf wrote the state it was given;
// the arriving redstone block is the neighbour visit that reads the power.
// vanilla: ShelfBlock.neighborChanged
func TestAShelfPowersUpWhenARedstoneBlockLandsBesideIt(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 5, 64, 4, "oak_shelf[facing=north]")
	servertest.ExpectBlockNamed(t, srv, 5, 64, 4, "minecraft:oak_shelf",
		map[string]string{"powered": "false", "side_chain": "unconnected"})

	c.ChatCommand("setblock 5 64 5 redstone_block")
	expectShelfSound(t, c, "minecraft:block.shelf.activate", 5, 64, 4)
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 5, 64, 4, "minecraft:oak_shelf", map[string]string{"powered": "true"})
}

// TestAShelfDropsItsSideChainWhenTheSignalGoes is the falling edge: a
// powered shelf whose side chain a command had left linked drops the link
// with its power when the signal goes, with the deactivate sound — and an
// arriving signal that matches POWERED writes and sounds nothing.
// vanilla: ShelfBlock.neighborChanged
func TestAShelfDropsItsSideChainWhenTheSignalGoes(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 5, 64, 4, "oak_shelf[facing=north,powered=true,side_chain=left]")
	servertest.Setblock(t, c, 5, 64, 5, "redstone_block")
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 5, 64, 4, "minecraft:oak_shelf",
		map[string]string{"powered": "true", "side_chain": "left"})

	c.ChatCommand("setblock 5 64 5 air")
	expectShelfSound(t, c, "minecraft:block.shelf.deactivate", 5, 64, 4)
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 5, 64, 4, "minecraft:oak_shelf",
		map[string]string{"powered": "false", "side_chain": "unconnected"})
}

// TestAShelfSwapsAWholeHeldStackWithOneCellInSurvival is the unpowered
// feature: a right-click on one cell of the front puts the whole held stack
// into that cell and empties the hand, a second click swaps the hand's stack
// with the cell's, a click with an empty hand takes the cell's stack whole,
// and a click on an empty cell with an empty hand passes, sounding and
// moving nothing. Each moving click plays its sound at the block.
// vanilla: ShelfBlock.swapSingleItem
func TestAShelfSwapsAWholeHeldStackWithOneCellInSurvival(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Testificate", servertest.OpsListing(t, "Testificate"))

	servertest.Setblock(t, c, 3, 64, 0, "oak_shelf[facing=north]")
	apples := servertest.ItemStack(t, "minecraft:apple", 3)
	srv.GiveSlot("Testificate", player.HotbarSlot, apples)
	c.Settle()

	// The shelf faces north, so the front is its north face; the cursor at
	// the middle of it names the middle cell, slot 1 of the vanilla 3x1 hit
	// grid.
	click := func() []servertest.PlaySoundEffect {
		return useOnBookshelfFace(t, c, protocol.HandMain, 3, 64, 0, protocol.FaceNorth, 0.5, 0.5, 0.5)
	}

	sounds := click()
	bookshelfSlotSound(t, sounds, "minecraft:block.shelf.place_item", 3, 64, 0)
	if got := srv.InventoryAt(3, 64, 0); len(got) != 3 || !got[0].Empty() || !got[1].Equal(apples) || !got[2].Empty() {
		t.Errorf("the shelf after the place holds %+v, want the three apples in the middle cell", got)
	}
	if got := srv.InventorySlot("Testificate", player.HotbarSlot); !got.Empty() {
		t.Errorf("the hand after placing a whole stack = %+v, want it spent", got)
	}

	wheat := servertest.ItemStack(t, "minecraft:wheat", 5)
	srv.GiveSlot("Testificate", player.HotbarSlot, wheat)
	c.Settle()
	sounds = click()
	bookshelfSlotSound(t, sounds, "minecraft:block.shelf.single_swap", 3, 64, 0)
	if got := srv.InventoryAt(3, 64, 0); len(got) != 3 || !got[1].Equal(wheat) {
		t.Errorf("the shelf after the swap holds %+v, want the five wheat in the middle cell", got)
	}
	if got := srv.InventorySlot("Testificate", player.HotbarSlot); !got.Equal(apples) {
		t.Errorf("the hand after the swap = %+v, want the shelf's apples back", got)
	}

	srv.GiveSlot("Testificate", player.HotbarSlot, protocol.ItemStack{})
	c.Settle()
	sounds = click()
	bookshelfSlotSound(t, sounds, "minecraft:block.shelf.take_item", 3, 64, 0)
	if got := srv.InventorySlot("Testificate", player.HotbarSlot); !got.Equal(wheat) {
		t.Errorf("the hand after the take = %+v, want the shelf's wheat", got)
	}
	if got := srv.InventoryAt(3, 64, 0); len(got) != 3 || !got[1].Empty() {
		t.Errorf("the shelf after the take holds %+v, want the middle cell empty", got)
	}

	srv.GiveSlot("Testificate", player.HotbarSlot, protocol.ItemStack{})
	c.Settle()
	if sounds := click(); len(sounds) != 0 {
		t.Errorf("the click on an empty cell with an empty hand played %+v, want silence", sounds)
	}
	if got := srv.InventorySlot("Testificate", player.HotbarSlot); !got.Empty() {
		t.Errorf("the hand after the passed click = %+v, want it empty", got)
	}
}

// TestAShelfSwapsItsCellsIntoTheFarHotbarWhenPowered is the powered feature:
// a shelf powered on its own is a side chain of one, so its three cells swap
// with the far end of the hotbar, vanilla slots 6 through 8, playing the
// multi swap once at the clicked shelf and leaving the selected slot out of
// it.
// vanilla: ShelfBlock.swapHotbar
func TestAShelfSwapsItsCellsIntoTheFarHotbarWhenPowered(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 5, 64, 4, "oak_shelf[facing=north,powered=true]")
	apples := servertest.ItemStack(t, "minecraft:apple", 3)
	bread := servertest.ItemStack(t, "minecraft:bread", 2)
	wheat := servertest.ItemStack(t, "minecraft:wheat", 7)
	if !srv.SetInventoryAt(5, 64, 4, 0, apples) ||
		!srv.SetInventoryAt(5, 64, 4, 1, bread) ||
		!srv.SetInventoryAt(5, 64, 4, 2, wheat) {
		t.Fatal("the shelf took no items")
	}
	farWheat := servertest.ItemStack(t, "minecraft:wheat", 5)
	farBread := servertest.ItemStack(t, "minecraft:bread", 9)
	farIron := servertest.ItemStack(t, "minecraft:iron_ingot", 4)
	srv.GiveSlot("Actor", 42, farWheat)
	srv.GiveSlot("Actor", 43, farBread)
	srv.GiveSlot("Actor", 44, farIron)
	stick := servertest.ItemStack(t, "minecraft:stick", 1)
	srv.GiveSlot("Actor", player.HotbarSlot, stick)
	c.Settle()

	sounds := useOnBookshelfFace(t, c, protocol.HandMain, 5, 64, 4, protocol.FaceNorth, 0.5, 0.5, 0.5)
	bookshelfSlotSound(t, sounds, "minecraft:block.shelf.multi_swap", 5, 64, 4)
	if len(sounds) != 1 {
		t.Errorf("the hotbar swap played %+v, want the multi swap alone", sounds)
	}
	if got := srv.InventoryAt(5, 64, 4); len(got) != 3 || !got[0].Equal(farWheat) || !got[1].Equal(farBread) || !got[2].Equal(farIron) {
		t.Errorf("the shelf after the swap holds %+v, want the far hotbar's stacks", got)
	}
	if got := srv.InventorySlot("Actor", 42); !got.Equal(apples) {
		t.Errorf("hotbar slot 42 after the swap = %+v, want the shelf's apples", got)
	}
	if got := srv.InventorySlot("Actor", 43); !got.Equal(bread) {
		t.Errorf("hotbar slot 43 after the swap = %+v, want the shelf's bread", got)
	}
	if got := srv.InventorySlot("Actor", 44); !got.Equal(wheat) {
		t.Errorf("hotbar slot 44 after the swap = %+v, want the shelf's wheat", got)
	}
	if got := srv.InventorySlot("Actor", player.HotbarSlot); !got.Equal(stick) {
		t.Errorf("the selected slot after the swap = %+v, want it untouched", got)
	}
}

// TestAShelfSideChainLinksItsPoweredNeighbours is the linking: three shelves
// facing north in a row power up one after another, each rise joining the
// powered ones into a side chain — the easternmost shelf the chain's left
// end, the westernmost the right end, a shelf between them the centre. A
// shelf powered alone stays unconnected.
// vanilla: ShelfBlock.updateSelfAndNeighborsOnPoweringUp
func TestAShelfSideChainLinksItsPoweredNeighbours(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 3, 64, 4, "oak_shelf[facing=north]")
	servertest.Setblock(t, c, 4, 64, 4, "oak_shelf[facing=north]")
	servertest.Setblock(t, c, 5, 64, 4, "oak_shelf[facing=north]")
	servertest.ExpectBlockNamed(t, srv, 4, 64, 4, "minecraft:oak_shelf", map[string]string{"side_chain": "unconnected"})

	servertest.Setblock(t, c, 3, 64, 5, "redstone_block")
	expectShelfSound(t, c, "minecraft:block.shelf.activate", 3, 64, 4)
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 3, 64, 4, "minecraft:oak_shelf", map[string]string{"side_chain": "unconnected"})

	servertest.Setblock(t, c, 4, 64, 5, "redstone_block")
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 4, 64, 4, "minecraft:oak_shelf", map[string]string{"side_chain": "left"})
	servertest.ExpectBlockNamed(t, srv, 3, 64, 4, "minecraft:oak_shelf", map[string]string{"side_chain": "right"})

	servertest.Setblock(t, c, 5, 64, 5, "redstone_block")
	c.Settle()
	servertest.ExpectBlockNamed(t, srv, 5, 64, 4, "minecraft:oak_shelf", map[string]string{"side_chain": "left"})
	servertest.ExpectBlockNamed(t, srv, 4, 64, 4, "minecraft:oak_shelf", map[string]string{"side_chain": "center"})
	servertest.ExpectBlockNamed(t, srv, 3, 64, 4, "minecraft:oak_shelf", map[string]string{"side_chain": "right"})
}

// TestASetblockWithATagKeepsAPoweredShelfLinked replaces an unpowered shelf
// with a powered one carrying items beside a powered shelf: the shelf's block
// type is unchanged, so the post-tag wake runs no removal hook to undo the
// link its placement made.
// vanilla: ServerLevel.updateNeighboursOnBlockSet, ShelfBlock.affectNeighborsAfterRemoval
func TestASetblockWithATagKeepsAPoweredShelfLinked(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	servertest.HoldTicks(t, srv)

	servertest.Setblock(t, c, 3, 64, 5, "redstone_block")
	servertest.Setblock(t, c, 4, 64, 5, "redstone_block")
	servertest.Setblock(t, c, 4, 64, 4, "oak_shelf[facing=north,powered=true]")
	servertest.Setblock(t, c, 3, 64, 4, "oak_shelf[facing=north] strict")
	servertest.Setblock(t, c, 3, 64, 4, `oak_shelf[facing=north,powered=true]{Items:[{Slot:0b,id:"minecraft:diamond",count:1}]}`)
	servertest.ExpectBlockNamed(t, srv, 4, 64, 4, "minecraft:oak_shelf", map[string]string{"side_chain": "left"})
	servertest.ExpectBlockNamed(t, srv, 3, 64, 4, "minecraft:oak_shelf", map[string]string{"side_chain": "right"})
}

// TestAShelfPowerEdgesWakeAQuasiPoweredPistonBelow: the shelf's POWERED write
// is flags 3, so the piston under it rechecks its quasi power (a redstone
// block beside the shelf) on both edges.
// vanilla: ShelfBlock.neighborChanged (setBlockAndUpdate)
func TestAShelfPowerEdgesWakeAQuasiPoweredPistonBelow(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	servertest.HoldTicks(t, srv)

	servertest.Setblock(t, c, 5, 64, 5, "piston[facing=east]")
	servertest.Setblock(t, c, 5, 65, 5, "oak_shelf[facing=north]")

	// One tick processes the move and two more land the moving block.
	const moveAndLand = 3
	servertest.Setblock(t, c, 6, 65, 5, "redstone_block")
	servertest.UntilTicks(t, srv, moveAndLand, "the piston head landing", func() bool {
		return registry.BlockOf(srv.BlockAt(6, 64, 5)) == registry.BlockPistonHead
	})
	servertest.ExpectBlockNamed(t, srv, 5, 65, 5, "minecraft:oak_shelf", map[string]string{"powered": "true"})
	servertest.ExpectBlockNamed(t, srv, 5, 64, 5, "minecraft:piston", map[string]string{"extended": "true"})

	servertest.Setblock(t, c, 6, 65, 5, "air")
	servertest.UntilTicks(t, srv, moveAndLand, "the piston base landing retracted", func() bool {
		state := srv.BlockAt(5, 64, 5)
		return registry.BlockOf(state) == registry.BlockPiston && !registry.StateBool(state, registry.PropExtended)
	})
	servertest.ExpectBlockNamed(t, srv, 5, 65, 5, "minecraft:oak_shelf", map[string]string{"powered": "false"})
}

// vanilla: SideChainPartBlock.setPart, PistonBaseBlock.getNeighborSignal
func TestAShelfChainChangeWakesAQuasiPoweredPistonBelow(t *testing.T) {
	t.Parallel()
	const shelf = "oak_shelf[facing=north"
	for _, step := range []struct {
		name          string
		startPart     string
		neighborShelf string
		neighborPower bool
		changeZ       int32
		changeBlock   string
		endPart       string
	}{
		{"placement", "unconnected", "", true, 5, shelf + ",powered=true]", "right"},
		{"removal", "right", shelf + ",powered=true,side_chain=left]", true, 5, "air", "unconnected"},
		{"power up", "unconnected", shelf + "]", false, 4, "redstone_block", "right"},
		{"power down", "right", shelf + ",powered=true,side_chain=left]", true, 4, "air", "unconnected"},
	} {
		t.Run(step.name, func(t *testing.T) {
			cfg := servertest.BlockTestConfig()
			cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
			srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
			servertest.HoldTicks(t, srv)

			servertest.Setblock(t, c, 5, 64, 5, "piston[facing=west]")
			servertest.Setblock(t, c, 5, 65, 5, shelf+",powered=true,side_chain="+step.startPart+"] strict")
			if step.neighborShelf != "" {
				servertest.Setblock(t, c, 6, 65, 5, step.neighborShelf+" strict")
			}
			if step.neighborPower {
				servertest.Setblock(t, c, 6, 65, 4, "redstone_block strict")
			}
			// Give the piston quasi power without waking it. Only a change to
			// the shelf directly above it should wake it in this setup.
			servertest.Setblock(t, c, 5, 66, 5, "redstone_block strict")
			const moveAndLand = 3
			servertest.RunTicks(t, srv, moveAndLand)
			servertest.ExpectBlockNamed(t, srv, 5, 64, 5, "minecraft:piston", map[string]string{"extended": "false"})

			servertest.Setblock(t, c, 6, 65, step.changeZ, step.changeBlock)
			servertest.ExpectBlockNamed(t, srv, 5, 65, 5, "minecraft:oak_shelf",
				map[string]string{"powered": "true", "side_chain": step.endPart})
			servertest.UntilTicks(t, srv, moveAndLand, "the quasi-powered piston head landing", func() bool {
				return registry.BlockOf(srv.BlockAt(4, 64, 5)) == registry.BlockPistonHead
			})
		})
	}
}

// vanilla: ShelfBlock.neighborChanged, Level.updateNeighbourForOutputSignal
func TestAShelfPowerEdgeWakesAComparatorThroughStone(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	servertest.HoldTicks(t, srv)

	servertest.Setblock(t, c, 4, 64, 5, `oak_shelf[facing=west]{Items:[{Slot:0b,id:"minecraft:diamond",count:1}]} strict`)
	servertest.Setblock(t, c, 5, 64, 5, "stone strict")
	servertest.Setblock(t, c, 6, 64, 5, "comparator[facing=west,powered=false] strict")
	// The tag load ran before the comparator existed. vanilla: BlockInput.place
	servertest.RunTicks(t, srv, 2)
	servertest.ExpectBlockNamed(t, srv, 6, 64, 5, "minecraft:comparator", map[string]string{"powered": "false"})

	servertest.Setblock(t, c, 4, 65, 5, "redstone_block")
	servertest.ExpectBlockNamed(t, srv, 4, 64, 5, "minecraft:oak_shelf", map[string]string{"powered": "true"})
	servertest.UntilTicks(t, srv, 2, "the comparator reading the shelf through stone", func() bool {
		return registry.StatePowered(srv.BlockAt(6, 64, 5))
	})
}

// vanilla: BlockInput.place, ComparatorBlock.checkTickOnNeighbor
func TestStrictShelfRetagWakesAnExistingComparatorOnlyOnChange(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	servertest.HoldTicks(t, srv)

	const slotZero = `oak_shelf[facing=west]{Items:[{Slot:0b,id:"minecraft:diamond",count:1}]} strict`
	servertest.Setblock(t, c, 4, 64, 5, slotZero)
	servertest.Setblock(t, c, 5, 64, 5, "stone strict")
	servertest.Setblock(t, c, 6, 64, 5, "comparator[facing=west,powered=false] strict")
	c.ChatCommand("setblock 4 64 5 " + slotZero)
	servertest.AwaitCommandFailure(t, c, "commands.setblock.failed")
	servertest.RunTicks(t, srv, 2)
	servertest.ExpectBlockNamed(t, srv, 6, 64, 5, "minecraft:comparator", map[string]string{"powered": "false"})

	servertest.Setblock(t, c, 4, 64, 5, `oak_shelf[facing=west]{Items:[{Slot:1b,id:"minecraft:diamond",count:1}]} strict`)
	servertest.RunTicks(t, srv, 1)
	servertest.ExpectBlockNamed(t, srv, 6, 64, 5, "minecraft:comparator", map[string]string{"powered": "false"})
	servertest.RunTicks(t, srv, 1)
	servertest.ExpectBlockNamed(t, srv, 6, 64, 5, "minecraft:comparator", map[string]string{"powered": "true"})
}
