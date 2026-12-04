package registry

import (
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
)

func ingredientFits(ingredient Ingredient, cell protocol.ItemStack) bool {
	return !cell.Empty() && slices.Contains(ingredient, cell.ItemID)
}

func resultFrom(id string, input protocol.ItemStack, item, count int32) protocol.ItemStack {
	result := input
	if item != 0 {
		result.ItemID = item
	}
	result.Count = count
	result.Raw = slices.Clone(input.Raw)
	dropMeaninglessRemovals(&result)
	return RecipeResult(id, result)
}

func dropMeaninglessRemovals(stack *protocol.ItemStack) {
	if stack.Removed == (protocol.Removals{}) {
		return
	}
	for _, name := range stack.RemovedNames() {
		if typ, ok := protocol.RemovableType(name); ok && !ItemHasComponentDefault(stack.ItemID, name) {
			stack.ResetComponent(typ)
		}
	}
}

func (r *TransmuteRecipe) result(cells []protocol.ItemStack, filled int) (protocol.ItemStack, bool) {
	if filled < int(r.MinMaterial)+1 || filled > int(r.MaxMaterial)+1 {
		return protocol.ItemStack{}, false
	}
	var input protocol.ItemStack
	materials := int32(0)
	for _, cell := range cells {
		switch {
		case cell.Empty():
		case ingredientFits(r.Input, cell):
			if !input.Empty() {
				return protocol.ItemStack{}, false
			}
			input = cell
		case ingredientFits(r.Material, cell):
			if materials++; materials > r.MaxMaterial {
				return protocol.ItemStack{}, false
			}
		default:
			return protocol.ItemStack{}, false
		}
	}
	if input.Empty() || materials < r.MinMaterial {
		return protocol.ItemStack{}, false
	}
	count := r.ResultCount
	if r.AddMaterialCount {
		count += materials
	}
	result := resultFrom(r.ID, input, r.ResultID, count)
	if count == 1 && (result.Empty() || input.Same(result)) {
		return protocol.ItemStack{}, false
	}
	return result, true
}

func (r *DyeRecipe) result(cells []protocol.ItemStack, filled int) (protocol.ItemStack, bool) {
	if filled < 2 {
		return protocol.ItemStack{}, false
	}
	var target protocol.ItemStack
	var dyes []int
	for _, cell := range cells {
		if cell.Empty() {
			continue
		}
		if ingredientFits(r.Target, cell) {
			if !target.Empty() {
				return protocol.ItemStack{}, false
			}
			target = cell
			continue
		}
		colour, ok := StackDyeColour(cell)
		if !ok || !ingredientFits(r.Dye, cell) {
			return protocol.ItemStack{}, false
		}
		dyes = append(dyes, int(colour))
	}
	if target.Empty() || len(dyes) == 0 {
		return protocol.ItemStack{}, false
	}
	current, has := target.DyedColorOf()
	result := resultFrom(r.ID, target, r.ResultID, r.ResultCount)
	result.SetDyedColor(mixDyes(current, has, dyes))
	return result, true
}

func (r *ImbueRecipe) result(cells []protocol.ItemStack, filled int) (protocol.ItemStack, bool) {
	if len(cells) != 9 || filled != 9 || !ingredientFits(r.Source, cells[4]) {
		return protocol.ItemStack{}, false
	}
	for i, cell := range cells {
		if i != 4 && !ingredientFits(r.Material, cell) {
			return protocol.ItemStack{}, false
		}
	}
	result := RecipeResult(r.ID, protocol.ItemStack{ItemID: r.ResultID, Count: r.ResultCount})
	if contents, ok := cells[4].PotionContentsOf(); ok {
		result.SetPotionContents(contents)
	}
	return result, true
}
