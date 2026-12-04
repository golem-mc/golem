package registry

import "github.com/golem-mc/golem/internal/protocol"

var writtenBookItem = MustItem("minecraft:written_book")

const bookCloneMaxGeneration = 1

func bookClone(cells []protocol.ItemStack) (result protocol.ItemStack, sourceCell int, ok bool) {
	copies := int32(0)
	sourceCell = -1
	for i, cell := range cells {
		switch {
		case cell.Empty():
		case cell.ItemID == writtenBookItem:
			book, has := cell.WrittenBookOf()
			if !has || book.Generation > bookCloneMaxGeneration || sourceCell >= 0 {
				return protocol.ItemStack{}, 0, false
			}
			sourceCell = i
		case Item(cell.ItemID).InTag(ItemTagIDBookCloningTarget):
			copies++
		default:
			return protocol.ItemStack{}, 0, false
		}
	}
	if sourceCell < 0 || copies == 0 {
		return protocol.ItemStack{}, 0, false
	}
	result = cells[sourceCell]
	result.Count = copies
	book, _ := result.WrittenBookOf()
	book.Generation++
	if !result.SetWrittenBook(book) {
		return protocol.ItemStack{}, 0, false
	}
	return result, sourceCell, true
}

func bookCloneResult(cells []protocol.ItemStack) (protocol.ItemStack, bool) {
	result, _, ok := bookClone(cells)
	return result, ok
}
