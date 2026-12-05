package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const (
	lecternPrevPage = 1
	lecternNextPage = 2
	lecternTakeBook = 3
	lecternJump     = 100
)

func lecternServer(t *testing.T) (*server.Server, *servertest.WindowedClient, *servertest.StepClock) {
	t.Helper()
	clock := servertest.NewStepClock()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig(), servertest.OpsListing(t, "Testificate"), func(s *server.Server) {
		s.SetTickClock(clock, nil)
		s.SetKeepAlive(time.Hour, time.Hour)
	})
	w := servertest.WindowedOf(t, "Testificate", connect())
	servertest.LayComparatorScene(t, w.Client, srv, 5, 64, 0)
	return srv, w, clock
}

func writableBookOf(t *testing.T, pages int) protocol.ItemStack {
	t.Helper()
	var value protocol.Buffer
	value.PutVarInt(int32(pages))
	for range pages {
		value.PutString("page")
		value.PutBool(false)
	}
	stack := servertest.ItemStack(t, "minecraft:writable_book", 1)
	stack.Raw = []protocol.RawComponent{{Type: protocol.DataComponentWritableBookContent, Data: value.Bytes()}}
	return stack
}

func putBookOnLectern(t *testing.T, srv *server.Server, w *servertest.WindowedClient, clock *servertest.StepClock, pages int) {
	t.Helper()
	servertest.Setblock(t, w.Client, 4, 64, 0, "minecraft:lectern[facing=north,has_book=false,powered=false]")
	srv.GiveSlot("Testificate", player.HotbarSlot, writableBookOf(t, pages))
	w.Settle()
	w.UseBlock(4, 64, 0)
	w.Settle()
	servertest.StepTicks(t, srv, clock, 4)
}

func lecternProps(t *testing.T, srv *server.Server) map[string]string {
	t.Helper()
	name, props := servertest.StatePropsOf(t, srv, 4, 64, 0)
	if name != "minecraft:lectern" {
		t.Fatalf("the block at the lectern is %s", name)
	}
	return props
}

func TestALecternTakesABookAndTurnsPages(t *testing.T) {
	t.Parallel()
	srv, w, clock := lecternServer(t)
	putBookOnLectern(t, srv, w, clock, 11)

	if props := lecternProps(t, srv); props["has_book"] != "true" || props["powered"] != "false" {
		t.Fatalf("the lectern after the book went on = %v, want has_book=true powered=false", props)
	}
	servertest.ExpectWirePower(t, srv, 6, 64, 0, "1")

	w.UseBlock(4, 64, 0)
	slots := w.ExpectContainerOpen(protocol.MenuLectern, false, 4, 64, 0)
	if len(slots) != 1 || slots[0].ItemID != servertest.ItemID(t, "minecraft:writable_book") {
		t.Fatalf("the lectern window holds %+v, want the book alone", slots)
	}
	w.AwaitWindowProperty(0, 0)

	w.ClickButton(lecternNextPage)
	w.AwaitWindowProperty(0, 1)
	if props := lecternProps(t, srv); props["powered"] != "true" {
		t.Errorf("the lectern after a page turn = %v, want powered=true", props)
	}
	servertest.StepTicks(t, srv, clock, 3)
	if props := lecternProps(t, srv); props["powered"] != "false" {
		t.Errorf("the lectern after the pulse = %v, want powered=false", props)
	}
	servertest.ExpectWirePower(t, srv, 6, 64, 0, "2")

	w.ClickButton(lecternJump + 10)
	w.AwaitWindowProperty(0, 10)
	servertest.StepTicks(t, srv, clock, 3)
	servertest.ExpectWirePower(t, srv, 6, 64, 0, "15")

	w.ClickButton(lecternNextPage)
	w.Settle()
	if props := lecternProps(t, srv); props["powered"] != "false" {
		t.Errorf("the lectern after a turn past the end = %v, want powered=false", props)
	}
	if tag, ok := srv.BlockEntityTagAt(4, 64, 0); !ok || tag["Page"] != nbt.Int(10) {
		t.Errorf("the lectern's saved page = %v, want 10", tag["Page"])
	}

	w.ClickButton(lecternPrevPage)
	w.AwaitWindowProperty(0, 9)
}

func TestALecternPowersItsNeighboursWhileThePageTurns(t *testing.T) {
	t.Parallel()
	srv, w, clock := lecternServer(t)
	stone, _ := registry.FindState("minecraft:stone", nil)
	wire, _ := registry.FindState("minecraft:redstone_wire", nil)
	srv.SetBlock(4, 63, 1, stone)
	srv.SetBlock(4, 64, 1, wire)
	putBookOnLectern(t, srv, w, clock, 3)
	if got := servertest.WirePowerAt(srv, 4, 64, 1); got != "0" {
		t.Fatalf("the wire beside a resting lectern carries %q, want 0", got)
	}

	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpen(protocol.MenuLectern, false, 4, 64, 0)
	w.AwaitWindowProperty(0, 0)
	w.ClickButton(lecternNextPage)
	w.AwaitWindowProperty(0, 1)
	if got := servertest.WirePowerAt(srv, 4, 64, 1); got != "15" {
		t.Errorf("the wire during the pulse carries %q, want 15", got)
	}
	servertest.StepTicks(t, srv, clock, 3)
	servertest.ExpectWirePower(t, srv, 4, 64, 1, "0")
}

func TestALecternGivesTheBookBack(t *testing.T) {
	t.Parallel()
	srv, w, clock := lecternServer(t)
	putBookOnLectern(t, srv, w, clock, 3)
	srv.GiveSlot("Testificate", player.HotbarSlot, protocol.ItemStack{})
	w.Settle()

	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpen(protocol.MenuLectern, false, 4, 64, 0)
	w.ClickButton(lecternTakeBook)
	w.Settle()
	servertest.StepTicks(t, srv, clock, 2)

	if props := lecternProps(t, srv); props["has_book"] != "false" {
		t.Errorf("the lectern after the take = %v, want has_book=false", props)
	}
	book := writableBookOf(t, 3)
	found := false
	for slot := range player.MainInvSlots {
		if got := srv.InventorySlot("Testificate", player.MainSlot+slot); got.Equal(book) {
			found = true
		}
	}
	if !found {
		t.Error("the taken book is not in the inventory")
	}
	servertest.ExpectWirePower(t, srv, 6, 64, 0, "0")
}

func TestABrokenLecternThrowsItsBook(t *testing.T) {
	t.Parallel()
	srv, w, clock := lecternServer(t)
	putBookOnLectern(t, srv, w, clock, 2)

	w.ChatCommand("setblock 4 64 0 minecraft:air destroy")
	w.Settle()
	var book *server.TestItem
	for _, it := range srv.ItemsInDimension("minecraft:overworld") {
		if it.Item == "minecraft:writable_book" {
			it := it
			book = &it
		}
	}
	if book == nil {
		t.Fatal("the broken lectern left no book")
	}
	if book.Z > 64 || book.Z < -1 {
		t.Errorf("the book lies at z=%.2f, want it toward the lectern's north side", book.Z)
	}
}

func TestALecternBookSurvivesTheSave(t *testing.T) {
	t.Parallel()
	srv, w, clock := lecternServer(t)
	putBookOnLectern(t, srv, w, clock, 5)
	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpen(protocol.MenuLectern, false, 4, 64, 0)
	w.AwaitWindowProperty(0, 0)
	w.ClickButton(lecternJump + 3)
	w.AwaitWindowProperty(0, 3)

	tag, ok := srv.BlockEntityTagAt(4, 64, 0)
	if !ok {
		t.Fatal("the lectern has no block entity")
	}
	if tag["Page"] != nbt.Int(3) {
		t.Errorf("Page = %v, want 3", tag["Page"])
	}
	book, ok := nbt.Get[nbt.Compound](tag, "Book")
	if !ok || book["id"] != nbt.String("minecraft:writable_book") {
		t.Errorf("Book = %v, want the writable book", tag["Book"])
	}
}

func openLectern(t *testing.T, w *servertest.WindowedClient) {
	t.Helper()
	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpen(protocol.MenuLectern, false, 4, 64, 0)
	w.AwaitWindowProperty(0, 0)
}

func TestAnAdventurePlayerTurnsPagesButCannotTakeTheBook(t *testing.T) {
	t.Parallel()
	srv, w, clock := lecternServer(t)
	putBookOnLectern(t, srv, w, clock, 4)
	w.ChatCommand("gamemode adventure")
	w.Settle()
	openLectern(t, w)
	w.ClickButton(lecternTakeBook)
	w.Settle()
	if props := lecternProps(t, srv); props["has_book"] != "true" {
		t.Errorf("the lectern after an adventure take = %v, want the book kept", props)
	}
	w.ClickButton(lecternNextPage)
	w.AwaitWindowProperty(0, 1)
}

func lecternWithBookData(t *testing.T) protocol.ItemStack {
	t.Helper()
	stack := servertest.ItemStack(t, "minecraft:lectern", 1)
	data := nbt.Compound{
		"Book": nbt.Compound{
			"id":    nbt.String("minecraft:written_book"),
			"count": nbt.Int(1),
			"components": nbt.Compound{
				"minecraft:written_book_content": nbt.Compound{
					"title":  nbt.Compound{"raw": nbt.String("t")},
					"author": nbt.String("a"),
					"pages": nbt.List{
						Elem: nbt.TypeCompound,
						Items: []nbt.Tag{
							nbt.Compound{"raw": nbt.String("hello")},
							nbt.Compound{"raw": nbt.String("world")},
						},
					},
				},
			},
		},
		"Page": nbt.Int(1),
	}
	if !stack.SetBlockEntityData(protocol.BlockEntityLectern, data) {
		t.Fatal("SetBlockEntityData refused the lectern")
	}
	return stack
}

func TestPlacingALecternWithBookDataSetsHasBook(t *testing.T) {
	t.Parallel()
	lecternItem := lecternWithBookData(t)

	startOp := func(t *testing.T) (*server.Server, *servertest.WindowedClient) {
		t.Helper()
		srv, connect := servertest.Start(t, servertest.BlockTestConfig(), servertest.OpsListing(t, "Testificate"))
		return srv, servertest.WindowedOf(t, "Testificate", connect())
	}

	t.Run("gamemaster", func(t *testing.T) {
		t.Parallel()
		srv, w := startOp(t)
		srv.GiveSlot("Testificate", player.HotbarSlot, lecternItem)
		w.Settle()

		w.PlaceBlock(4, 63, 0, protocol.FaceTop)
		w.ExpectBlockAck()
		w.Settle()

		if props := lecternProps(t, srv); props["has_book"] != "true" {
			t.Fatalf("placed lectern props = %v, want has_book=true", props)
		}
		w.UseBlock(4, 64, 0)
		slots := w.ExpectContainerOpen(protocol.MenuLectern, false, 4, 64, 0)
		if len(slots) != 1 || slots[0].ItemID != servertest.ItemID(t, "minecraft:written_book") {
			t.Fatalf("lectern window holds %+v, want the written book", slots)
		}
		w.AwaitWindowProperty(0, 1)
	})

	t.Run("gamemaster_without_book", func(t *testing.T) {
		t.Parallel()
		srv, w := startOp(t)
		noBook := servertest.ItemStack(t, "minecraft:lectern", 1)
		if !noBook.SetBlockEntityData(protocol.BlockEntityLectern, nbt.Compound{"Page": nbt.Int(0)}) {
			t.Fatal("SetBlockEntityData refused the lectern")
		}
		srv.GiveSlot("Testificate", player.HotbarSlot, noBook)
		w.Settle()

		w.PlaceBlock(4, 63, 0, protocol.FaceTop)
		w.ExpectBlockAck()
		w.Settle()

		if props := lecternProps(t, srv); props["has_book"] != "false" {
			t.Fatalf("placed lectern without Book props = %v, want has_book=false", props)
		}
	})

	t.Run("block_state_override", func(t *testing.T) {
		t.Parallel()
		srv, w := startOp(t)
		overridden := lecternWithBookData(t)
		overridden.SetBlockStateProperties(map[string]string{"has_book": "false"})
		srv.GiveSlot("Testificate", player.HotbarSlot, overridden)
		w.Settle()

		w.PlaceBlock(4, 63, 0, protocol.FaceTop)
		w.ExpectBlockAck()
		w.Settle()

		if props := lecternProps(t, srv); props["has_book"] != "false" {
			t.Fatalf("placed lectern with block_state override props = %v, want has_book=false", props)
		}
	})

	t.Run("non_operator", func(t *testing.T) {
		t.Parallel()
		srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())
		srv.GiveSlot("Testificate", player.HotbarSlot, lecternItem)
		w.Settle()

		w.PlaceBlock(4, 63, 0, protocol.FaceTop)
		w.ExpectBlockAck()
		w.Settle()

		if props := lecternProps(t, srv); props["has_book"] != "false" {
			t.Fatalf("non-op placed lectern props = %v, want has_book=false", props)
		}
		if tag, ok := srv.BlockEntityTagAt(4, 64, 0); ok {
			if _, has := tag["Book"]; has {
				t.Errorf("non-op placed lectern kept Book in block entity: %v", tag)
			}
		}
	})

	t.Run("survival_operator", func(t *testing.T) {
		t.Parallel()
		srv, w := startOp(t)
		w.ChatCommand("gamemode survival")
		w.Settle()
		srv.GiveSlot("Testificate", player.HotbarSlot, lecternItem)
		w.Settle()

		w.PlaceBlock(4, 63, 0, protocol.FaceTop)
		w.ExpectBlockAck()
		w.Settle()

		if props := lecternProps(t, srv); props["has_book"] != "false" {
			t.Fatalf("survival-op placed lectern props = %v, want has_book=false", props)
		}
	})
}
