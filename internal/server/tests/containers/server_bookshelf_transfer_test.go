package containers

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestHopperTransfersRecordTheActualBookshelfSlot(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	servertest.HoldTicks(t, srv)
	const shelf = `minecraft:chiseled_bookshelf{Items:[{Slot:2b,id:"minecraft:book",count:1},{Slot:4b,id:"minecraft:enchanted_book",count:1}]}`
	servertest.LayComparatorScene(t, c, srv, 5, 65, 0)
	servertest.Setblock(t, c, 4, 64, 0, "minecraft:hopper[facing=down]")
	servertest.Setblock(t, c, 4, 65, 0, shelf)

	servertest.CartRails(t, srv, 3, 5)
	servertest.Setblock(t, c, 4, 65, 1, shelf)
	cart := srv.SpawnMinecartOfKind("minecraft:hopper_minecart", 4.5, 64.0625, 1.5)

	servertest.LayComparatorScene(t, c, srv, 5, 65, 4)
	servertest.Setblock(t, c, 4, 65, 4, `minecraft:chiseled_bookshelf[slot_0_occupied=true,slot_1_occupied=true]{Items:[{Slot:0b,id:"minecraft:book",count:1}]}`)
	servertest.Setblock(t, c, 4, 66, 4, `minecraft:hopper[facing=down]{Items:[{Slot:0b,id:"minecraft:book",count:1}]}`)

	servertest.RunTicks(t, srv, 1)
	book := servertest.ItemStack(t, "minecraft:book", 1)
	if got := srv.InventoryAt(4, 64, 0); len(got) != 5 || !got[0].Equal(book) {
		t.Fatalf("hopper inventory after one tick = %v, want the book from slot 2", got)
	}
	if got := srv.MinecartCargoAt(cart, 0); !got.Equal(book) {
		t.Errorf("minecart cargo after one tick = %v, want the book from slot 2", got)
	}
	c.ChatCommand("data get block 4 65 0 last_interacted_slot")
	c.ExpectCommandFeedback("commands.data.block.query", "4", "65", "0", "2")
	c.ChatCommand("data get block 4 65 1 last_interacted_slot")
	c.ExpectCommandFeedback("commands.data.block.query", "4", "65", "1", "2")
	c.ChatCommand("data get block 4 65 4 last_interacted_slot")
	c.ExpectCommandFeedback("commands.data.block.query", "4", "65", "4", "1")
	if _, props := servertest.StatePropsOf(t, srv, 4, 65, 0); props["slot_2_occupied"] != "false" || props["slot_4_occupied"] != "true" {
		t.Errorf("bookshelf after the pull = %v, want only slot 4 occupied", props)
	}

	servertest.RunTicks(t, srv, 2)
	if got := servertest.WirePowerAt(srv, 6, 65, 0); got != "3" {
		t.Errorf("comparator wire power after the pull = %q, want 3", got)
	}
	if got := servertest.WirePowerAt(srv, 6, 65, 4); got != "2" {
		t.Errorf("comparator wire power after the push = %q, want 2", got)
	}
}
