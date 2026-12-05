package rules

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func EditBookSlot(slot int32) (index int32, offHand, ok bool) {
	switch {
	case slot == 40:
		return 0, true, true
	case slot >= 0 && slot < 9:
		return slot, false, true
	}
	return 0, false, false
}

func EditBook(stack protocol.ItemStack, pages []string, title string, signing bool, author string) (protocol.ItemStack, bool) {
	isWritable := registry.Item(stack.ItemID) == registry.ItemWritableBook && !stack.Empty()
	_, hasContent := stack.WritableBookOf()
	if !isWritable && !hasContent {
		return stack, false
	}
	if !signing {
		edited := stack
		if isWritable && len(pages) == 0 {

			edited.RemoveWritableBook()
			return edited, true
		}
		content := protocol.WritableBook{Pages: make([]protocol.FilterablePage, 0, len(pages))}
		for _, page := range pages {
			content.Pages = append(content.Pages, protocol.FilterablePage{Raw: page})
		}
		if !edited.SetWritableBook(content) {
			return stack, false
		}
		return edited, true
	}

	signed := stack
	signed.ItemID = int32(registry.ItemWrittenBook)
	texts := make([]protocol.WrittenPage, 0, len(pages))
	for _, page := range pages {
		texts = append(texts, protocol.WrittenPage{Raw: protocol.Text{Text: page}})
	}
	if !signed.SetWrittenBook(protocol.WrittenBook{
		Title:    title,
		Author:   author,
		Pages:    texts,
		Resolved: true,
	}) {
		return stack, false
	}
	signed.RemoveWritableBook()
	return signed, true
}

func OpensBook(stack protocol.ItemStack) bool {
	if _, ok := stack.WrittenBookOf(); stack.Empty() || !ok {
		return false
	}
	return registry.Item(stack.ItemID) == registry.ItemWrittenBook || registry.Item(stack.ItemID) == registry.ItemWritableBook
}

func ResolveBook(stack protocol.ItemStack, resolve func(protocol.Text) protocol.Text) (protocol.ItemStack, bool) {
	book, ok := stack.WrittenBookOf()
	if !ok || book.Resolved {
		return stack, false
	}
	pages := make([]protocol.WrittenPage, len(book.Pages))
	for i, page := range book.Pages {
		pages[i].Raw = resolve(page.Raw)
		if page.Filtered != nil {
			filtered := resolve(*page.Filtered)
			pages[i].Filtered = &filtered
		}
	}
	book.Pages, book.Resolved = pages, true
	resolved := stack
	if !resolved.SetWrittenBook(book) {
		return stack, false
	}
	return resolved, true
}
