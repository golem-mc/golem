package registry

import (
	"slices"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
)

var shieldItem = MustItem("minecraft:shield")

// CraftRemainders returns the stack each grid cell leaves behind when a craft spends one of it, index for index with the cells: the item's own crafting remainder, and for a banner duplicate or book clone the source too.
func CraftRemainders(cells []protocol.ItemStack) []protocol.ItemStack {
	remainders := make([]protocol.ItemStack, len(cells))
	_, sourceCell, duplicate := bannerDuplicate(cells)
	if _, cloneCell, cloning := bookClone(cells); cloning {
		sourceCell, duplicate = cloneCell, true
	}
	for i, cell := range cells {
		if cell.Empty() {
			continue
		}
		if remainder := CraftingRemainder(cell.ItemID); !remainder.Empty() {
			remainders[i] = remainder
			continue
		}
		if duplicate && i == sourceCell {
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

func shieldDecoration(cells []protocol.ItemStack) (protocol.ItemStack, bool) {
	i, j, ok := gridPair(cells)
	if !ok {
		return protocol.ItemStack{}, false
	}
	banner, shield := cells[i], cells[j]
	if _, ok := bannerColor(banner.ItemID); !ok {
		banner, shield = shield, banner
	}
	dye, ok := bannerColor(banner.ItemID)
	if !ok || shield.ItemID != shieldItem || bannerPatternCount(shield) > 0 {
		return protocol.ItemStack{}, false
	}
	result := shield
	result.Count = 1
	if layers, _ := banner.BannerPatternsOf(); len(layers) > 0 {
		result.SetBannerPatterns(layers)
	}
	result.SetBaseColor(dye)
	return result, true
}

func bannerDuplicateResult(cells []protocol.ItemStack) (protocol.ItemStack, bool) {
	source, _, ok := bannerDuplicate(cells)
	return source, ok
}

func bannerDuplicate(cells []protocol.ItemStack) (source protocol.ItemStack, sourceCell int, ok bool) {
	i, j, ok := gridPair(cells)
	if !ok {
		return protocol.ItemStack{}, 0, false
	}
	stacks, at := [2]protocol.ItemStack{cells[i], cells[j]}, [2]int{i, j}
	first, second := bannerPatternCount(stacks[0]), bannerPatternCount(stacks[1])
	if _, banner := bannerColor(stacks[0].ItemID); !banner ||
		stacks[0].ItemID != stacks[1].ItemID ||
		first > 6 || second > 6 || (first > 0) == (second > 0) {
		return protocol.ItemStack{}, 0, false
	}
	which := 0
	if second > 0 {
		which = 1
	}
	source = stacks[which]
	source.Count = 1
	return source, at[which], true
}
