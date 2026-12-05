package items

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
	"slices"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func bookEditor(t *testing.T) (*server.Server, *servertest.Client) {
	t.Helper()
	return bookEditorIn(t, "survival")
}

func bookEditorIn(t *testing.T, mode string) (*server.Server, *servertest.Client) {
	t.Helper()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = mode
	srv, c := servertest.Join(t, cfg, "Actor")
	return srv, c
}

func writablePagesValue(pages ...string) []byte {
	var b protocol.Buffer
	b.PutVarInt(int32(len(pages)))
	for _, page := range pages {
		b.PutString(page)
		b.PutBool(false)
	}
	return b.Bytes()
}

func writtenValue(title, author string, pages ...string) []byte {
	var b protocol.Buffer
	b.PutString(title)
	b.PutBool(false)
	b.PutString(author)
	b.PutVarInt(0)
	b.PutVarInt(int32(len(pages)))
	for _, page := range pages {
		b.PutText(protocol.Text{Text: page})
		b.PutBool(false)
	}
	b.PutBool(true)
	return b.Bytes()
}

func writableBook(t *testing.T, pages ...string) protocol.ItemStack {
	t.Helper()
	stack := servertest.ItemStack(t, "minecraft:writable_book", 1)
	stack.Raw = append(stack.Raw, protocol.RawComponent{
		Type: protocol.DataComponentWritableBookContent,
		Data: writablePagesValue(pages...),
	})
	return stack
}

func writtenBook(t *testing.T, title, author string, pages ...string) protocol.ItemStack {
	t.Helper()
	stack := servertest.ItemStack(t, "minecraft:written_book", 1)
	stack.Raw = append(stack.Raw, protocol.RawComponent{
		Type: protocol.DataComponentWrittenBookContent,
		Data: writtenValue(title, author, pages...),
	})
	return stack
}

func testPagesOf(t *testing.T, stack protocol.ItemStack) ([]string, bool) {
	t.Helper()
	for _, raw := range stack.Raw {
		if raw.Type != protocol.DataComponentWritableBookContent {
			continue
		}
		r := protocol.NewReader(raw.Data)
		count := r.ReadVarInt()
		pages := make([]string, 0, count)
		for range count {
			pages = append(pages, r.ReadString(1024))
			if r.ReadBool() {
				r.ReadString(1024)
			}
		}
		if r.Err() != nil {
			t.Fatalf("the writable book's pages did not read back")
		}
		return pages, true
	}
	return nil, false
}

func testWrittenOf(t *testing.T, stack protocol.ItemStack) (title, author string, pages []string, generation int32, resolved bool, ok bool) {
	t.Helper()
	for _, raw := range stack.Raw {
		if raw.Type != protocol.DataComponentWrittenBookContent {
			continue
		}
		r := protocol.NewReader(raw.Data)
		title = r.ReadString(32)
		if r.ReadBool() {
			r.ReadString(32)
		}
		author = r.ReadString(32767)
		generation = r.ReadVarInt()
		count := r.ReadVarInt()
		for range count {
			text, ok := protocol.ReadText(r)
			if !ok {
				t.Fatalf("a written page did not read back as a text component")
			}
			pages = append(pages, text.Text)
			if r.ReadBool() {
				protocol.ReadText(r)
			}
		}
		resolved = r.ReadBool()
		if r.Err() != nil {
			t.Fatalf("the written book's contents did not read back")
		}
		return title, author, pages, generation, resolved, true
	}
	return "", "", nil, 0, false, false
}

func editBook(c *servertest.Client, slot int32, pages []string, title string, signing bool) {
	c.T.Helper()
	c.Send(protocol.IDPlayEditBook, func(b *protocol.Buffer) {
		b.PutVarInt(slot)
		b.PutVarInt(int32(len(pages)))
		for _, page := range pages {
			b.PutString(page)
		}
		if signing {
			b.PutBool(true)
			b.PutString(title)
		} else {
			b.PutBool(false)
		}
	})
}

func useItemHand(c *servertest.Client, hand int32) {
	c.T.Helper()
	c.Send(protocol.IDPlayUseItem, func(b *protocol.Buffer) {
		b.PutVarInt(hand)
		b.PutVarInt(0)
		b.PutF32(0)
		b.PutF32(0)
	})
}

func expectBookCorrection(t *testing.T, c *servertest.Client) (int16, protocol.ItemStack) {
	t.Helper()
	r := protocol.NewReader(c.ExpectPlay(protocol.IDPlayContainerSlot))
	if window := r.ReadVarInt(); window != 0 {
		t.Fatalf("the correction named window %d, want the player's own", window)
	}
	r.ReadVarInt() // the state ID the correction rides in
	slot := r.ReadI16()
	stack, ok := r.ReadSlot()
	if !ok {
		t.Fatalf("the correction's stack did not read back")
	}
	return slot, stack
}

func expectNothingFromTheBooks(t *testing.T, c *servertest.Client) {
	t.Helper()
	c.SettleAndCollect(func(id int32, _ []byte) {
		switch id {
		case protocol.IDPlayContainerSlot:
			t.Error("an edit that changed nothing still corrected a slot")
		case protocol.IDPlayOpenBook:
			t.Error("a book the server would not open still opened")
		case protocol.IDPlayEntityAnimation:
			t.Error("a book use still swung the arm")
		case protocol.IDPlayAckBlockChange:
		}
	})
}

func expectEditBookRejected(t *testing.T, c *servertest.Client) {
	t.Helper()
	servertest.ExpectDisconnect(t, c, protocol.Text{
		Translate: "disconnect.genericReason",
		With: []protocol.Text{{Text: "Internal Exception: io.netty.handler.codec.DecoderException: " +
			"Failed to decode packet 'serverbound/minecraft:edit_book'"}},
	})
}

func TestEditBookUpdatesPages(t *testing.T) {
	t.Parallel()
	srv, c := bookEditor(t)

	srv.GiveSlot("Actor", player.HotbarSlot+3, writableBook(t, "old page"))
	c.Settle()

	editBook(c, 3, []string{"Hello", "Page two"}, "", false)
	slot, stack := expectBookCorrection(t, c)
	if slot != int16(player.HotbarSlot+3) {
		t.Errorf("the correction named slot %d, want the edited hotbar slot's %d", slot, player.HotbarSlot+3)
	}
	if stack.ItemID != servertest.ItemID(t, "minecraft:writable_book") || stack.Count != 1 {
		t.Errorf("the edited book = item %d count %d, want the book and quill it was", stack.ItemID, stack.Count)
	}
	if got, ok := testPagesOf(t, stack); !ok || !slices.Equal(got, []string{"Hello", "Page two"}) {
		t.Errorf("the edited pages = %v (present %v), want the sent two", got, ok)
	}
	got, ok := testPagesOf(t, srv.InventorySlot("Actor", player.HotbarSlot+3))
	if !ok || !slices.Equal(got, []string{"Hello", "Page two"}) {
		t.Errorf("the book the server keeps = %v (present %v), want the sent two", got, ok)
	}
}

func TestEditBookWritesAFreshBook(t *testing.T) {
	t.Parallel()
	srv, c := bookEditor(t)

	srv.GiveSlot("Actor", player.HotbarSlot+8, servertest.ItemStack(t, "minecraft:writable_book", 1))
	c.Settle()

	editBook(c, 8, []string{"First"}, "", false)
	_, stack := expectBookCorrection(t, c)
	if got, ok := testPagesOf(t, stack); !ok || !slices.Equal(got, []string{"First"}) {
		t.Errorf("the fresh book's pages = %v (present %v), want the sent one", got, ok)
	}

	editBook(c, 8, nil, "Signed", true)
	_, stack = expectBookCorrection(t, c)
	if stack.ItemID != servertest.ItemID(t, "minecraft:written_book") {
		t.Errorf("the signed fresh book is item %d, want the written book", stack.ItemID)
	}
}

func TestEditBookSignsTheBook(t *testing.T) {
	t.Parallel()
	srv, c := bookEditor(t)

	srv.GiveSlot("Actor", player.HotbarSlot, writableBook(t, "Once upon"))
	c.Settle()

	editBook(c, 0, []string{"Once upon", "a time"}, "The Tale", true)
	slot, stack := expectBookCorrection(t, c)
	if slot != int16(player.HotbarSlot) {
		t.Errorf("the correction named slot %d, want the signed hotbar slot's %d", slot, player.HotbarSlot)
	}
	if stack.ItemID != servertest.ItemID(t, "minecraft:written_book") || stack.Count != 1 {
		t.Errorf("the signed book = item %d count %d, want one written book", stack.ItemID, stack.Count)
	}
	title, author, pages, generation, resolved, ok := testWrittenOf(t, stack)
	if !ok || title != "The Tale" || author != "Actor" ||
		!slices.Equal(pages, []string{"Once upon", "a time"}) || generation != 0 || !resolved {
		t.Errorf("the signed contents = %q by %q, pages %v, generation %d, resolved %v (present %v), "+
			"want The Tale by Actor, its two pages, the first generation, resolved",
			title, author, pages, generation, resolved, ok)
	}
	if _, hasPages := testPagesOf(t, stack); hasPages {
		t.Errorf("the signed book still carries a writable_book_content")
	}
	if _, _, _, _, _, ok := testWrittenOf(t, srv.InventorySlot("Actor", player.HotbarSlot)); !ok {
		t.Errorf("the book the server keeps carries no written_book_content")
	}
}

func TestOpenBookOpensWhatItsHandHolds(t *testing.T) {
	t.Parallel()
	srv, c := bookEditor(t)

	srv.GiveSlot("Actor", player.HotbarSlot, writtenBook(t, "Tale", "Author", "once"))
	srv.GiveSlot("Actor", player.OffHandSlot, writtenBook(t, "Other", "Author"))
	c.Settle()

	useItemHand(c, protocol.HandMain)
	if hand := protocol.NewReader(c.ExpectPlay(protocol.IDPlayOpenBook)).ReadVarInt(); hand != protocol.HandMain {
		t.Errorf("the open book named hand %d, want the main hand's %d", hand, protocol.HandMain)
	}

	useItemHand(c, protocol.HandOff)
	if hand := protocol.NewReader(c.ExpectPlay(protocol.IDPlayOpenBook)).ReadVarInt(); hand != protocol.HandOff {
		t.Errorf("the open book named hand %d, want the off hand's %d", hand, protocol.HandOff)
	}
}

func TestOpenBookResolvesNbtAndHovers(t *testing.T) {
	t.Parallel()
	srv, c := bookEditor(t)
	srv.RunLine(`data modify storage t:s v set value "Hi"`)
	srv.RunLine(`data modify storage t:s parts set value [{selector:"@s"},{text:"!"}]`)
	pages := []nbt.Tag{
		nbt.Compound{"nbt": nbt.String("v"), "storage": nbt.String("t:s")},
		nbt.Compound{"text": nbt.String("Hover"), "hover_event": nbt.Compound{
			"action": nbt.String("show_text"), "value": nbt.Compound{"selector": nbt.String("@s")},
		}},
		nbt.Compound{"nbt": nbt.String("parts[]"), "storage": nbt.String("t:s"), "interpret": nbt.Byte(1), "separator": nbt.String("/")},
	}
	var value protocol.Buffer
	value.PutString("Tale")
	value.PutBool(false)
	value.PutString("Author")
	value.PutVarInt(0)
	value.PutVarInt(int32(len(pages)))
	for _, page := range pages {
		value.PutText(protocol.Text{Raw: page})
		value.PutBool(false)
	}
	value.PutBool(false)
	book := servertest.ItemStack(t, "minecraft:written_book", 1)
	book.Raw = append(book.Raw, protocol.RawComponent{Type: protocol.DataComponentWrittenBookContent, Data: value.Bytes()})
	srv.GiveSlot("Actor", player.HotbarSlot, book)
	c.Settle()

	useItemHand(c, protocol.HandMain)
	_, stack := expectBookCorrection(t, c)
	c.ExpectPlay(protocol.IDPlayOpenBook)
	content, ok := stack.WrittenBookOf()
	if !ok || !content.Resolved || len(content.Pages) != len(pages) {
		t.Fatalf("the used book = %+v (ok %v), want %d resolved pages", content, ok, len(pages))
	}
	for i, want := range []string{`"Hi"`, "Hover", "Actor/!"} {
		if got := content.Pages[i].Raw.Plain(); got != want {
			t.Errorf("page %d = %q, want %q", i, got, want)
		}
	}
	hover := content.Pages[1].Raw.HoverText
	if hover == nil || hover.Plain() != "Actor" {
		t.Errorf("hover = %+v, want Actor", hover)
	}
}

func TestGiveDynamicWrittenBookOpensResolvedPages(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Actor", servertest.OpsListing(t, "Actor"))
	servertest.HoldTicks(t, srv)
	c.ChatCommand(`data modify storage t:s v set value "Bye"`)
	c.ExpectSystemChat("commands.data.storage.modified", false, protocol.Text{Text: "t:s"})
	srv.RunLine(`scoreboard objectives add o dummy`)
	srv.RunLine(`scoreboard players set Actor o 42`)
	c.ChatCommand(`give @s minecraft:written_book[minecraft:written_book_content={title:"Review",author:"Tester",pages:[{nbt:"v",storage:"t:s"},{raw:{selector:"@s"},filtered:{nbt:"v",storage:"t:s"}},{score:{name:"*",objective:"o"}},{text:"Hover",hover_event:{action:"show_text",value:{nbt:"v",storage:"t:s"}}}]}]`)
	r := protocol.NewReader(c.ExpectWithinTicks(srv, 2, protocol.IDPlayContainerSlot))
	window := r.ReadVarInt()
	r.ReadVarInt() // state ID
	slot := r.ReadI16()
	count, item := r.ReadVarInt(), r.ReadVarInt()
	added, removed := r.ReadVarInt(), r.ReadVarInt()
	component := r.ReadVarInt()
	if window != 0 || slot != player.HotbarSlot || count != 1 || registry.Item(item) != registry.ItemWrittenBook ||
		added != 1 || removed != 0 || component != protocol.DataComponentWrittenBookContent {
		t.Fatalf("given slot header = window %d slot %d count %d item %d added %d removed %d component %d", window, slot, count, item, added, removed, component)
	}
	given := protocol.ItemStack{ItemID: item, Count: count, Raw: []protocol.RawComponent{{Type: component, Data: r.Rest()}}}
	book, ok := given.WrittenBookOf()
	if !ok || book.Resolved || len(book.Pages) != 4 || book.Pages[1].Filtered == nil {
		t.Fatalf("given book = %+v, %v; want four unresolved pages and a filtered twin", book, ok)
	}
	if tag := protocol.TextTag(book.Pages[0].Raw); !nbt.Equal(tag, nbt.Compound{"nbt": nbt.String("v"), "storage": nbt.String("t:s")}) {
		t.Fatalf("given NBT page = %v, want the unresolved component", tag)
	}
	c.Settle()
	useItemHand(c, protocol.HandMain)
	_, stack := expectBookCorrection(t, c)
	if hand := protocol.NewReader(c.ExpectPlay(protocol.IDPlayOpenBook)).ReadVarInt(); hand != protocol.HandMain {
		t.Fatalf("opened hand %d, want main hand", hand)
	}
	book, ok = stack.WrittenBookOf()
	if !ok || !book.Resolved || len(book.Pages) != 4 {
		t.Fatalf("opened book = %+v, %v; want four resolved pages", book, ok)
	}
	for i, want := range []string{`"Bye"`, "Actor", "42", "Hover"} {
		if got := book.Pages[i].Raw.Plain(); got != want {
			t.Errorf("page %d = %q, want %q", i, got, want)
		}
	}
	if twin := book.Pages[1].Filtered; twin == nil || twin.Plain() != `"Bye"` {
		t.Errorf("filtered page = %+v, want quoted Bye", twin)
	}
	if hover := book.Pages[3].Raw.HoverText; hover == nil || hover.Plain() != `"Bye"` {
		t.Errorf("hover = %+v, want quoted Bye", hover)
	}
	if tag := protocol.TextTag(book.Pages[0].Raw); !strings.Contains(nbt.Stringify(tag), "green") {
		t.Errorf("resolved NBT page = %v, want green string styling", tag)
	}
}
