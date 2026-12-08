package registry

import (
	"slices"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
)

// CraftRemainders returns the stack each grid cell leaves behind when a craft spends one of it, index for index with the cells: the item's own crafting remainder, and for a banner duplicate or book clone the source too.
func CraftRemainders(cells []protocol.ItemStack) []protocol.ItemStack {
	remainders := make([]protocol.ItemStack, len(cells))
	width := int32(3)
	if len(cells) == 4 {
		width = 2
	}
	sourceCell := -1
	if hit, ok := recipes().matchCraft(cells, width); ok {
		sourceCell = hit.source
	}
	for i, cell := range cells {
		if cell.Empty() {
			continue
		}
		if remainder := CraftingRemainder(cell.ItemID); !remainder.Empty() {
			remainders[i] = remainder
			continue
		}
		if i == sourceCell {
			remainders[i] = cell
			remainders[i].Count = 1
		}
	}
	return remainders
}

func bannerPatternCount(stack protocol.ItemStack) int {
	layers, _ := stack.BannerPatternsOf()
	return len(layers)
}

func bannerColor(item int32) (int32, bool) {
	name, ok := ItemName(item)
	if !ok {
		return 0, false
	}
	colour, ok := strings.CutSuffix(strings.TrimPrefix(name, "minecraft:"), "_banner")
	if !ok {
		return 0, false
	}
	dye := slices.Index(DyeNames, colour)
	return int32(dye), dye >= 0
}

func gridPair(cells []protocol.ItemStack) (first, second int, ok bool) {
	filled := 0
	for i := range cells {
		if cells[i].Empty() {
			continue
		}
		switch filled {
		case 0:
			first = i
		case 1:
			second = i
		default:
			return 0, 0, false
		}
		filled++
	}
	return first, second, filled == 2
}
