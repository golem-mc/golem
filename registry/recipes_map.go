package registry

import "github.com/golem-mc/golem/internal/protocol"

func mapExtend(cells []protocol.ItemStack) (protocol.ItemStack, bool) {
	const centre = 4
	if len(cells) != 9 || !Item(cells[centre].ItemID).InTag(ItemTagIDExtendableMaps) {
		return protocol.ItemStack{}, false
	}
	for i, cell := range cells {
		if i != centre && (cell.Empty() || Item(cell.ItemID) != ItemPaper) {
			return protocol.ItemStack{}, false
		}
	}
	result := cells[centre]
	result.Count = 1
	result.SetMapPostProcessing(protocol.MapPostProcessingScale)
	return result, true
}
