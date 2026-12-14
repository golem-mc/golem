package registry

import (
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
)

// CraftResult returns the stack the result slot shows for a grid, empty when no recipe matches.
func CraftResult(cells []protocol.ItemStack, width int32) protocol.ItemStack {
	_, result := CraftMatch(cells, width)
	return result
}

// CraftingRecipeIsSpecial reports whether id is a crafting_decorated_pot or crafting_special_* recipe, which limited crafting does not lock.
func CraftingRecipeIsSpecial(id string) bool {
	_, ok := recipes().isSpecial[id]
	return ok
}

// CraftMatch returns the ID of the recipe a grid crafts and its result, both empty when none matches.
func CraftMatch(cells []protocol.ItemStack, width int32) (string, protocol.ItemStack) {
	hit, ok := recipes().matchCraft(cells, width)
	if !ok {
		return "", protocol.ItemStack{}
	}
	return hit.id, hit.result
}

func (s *recipeSet) matchCraft(cells []protocol.ItemStack, width int32) (craftHit, bool) {
	filled := 0
	for i := range cells {
		if !cells[i].Empty() {
			filled++
		}
	}
	if filled == 0 {
		return craftHit{}, false
	}
	grid := gridBoxOf(cells, width)
	for _, ref := range s.craftOrder {
		if ref.cells != 0 && int(ref.cells) != filled {
			continue
		}
		switch ref.kind {
		case craftShaped:
			if r := &s.shaped[ref.index]; shapedIn(r, ref.symmetric, cells, width, grid) {
				return craftHit{id: r.ID, result: RecipeResult(r.ID, protocol.ItemStack{ItemID: r.ResultID, Count: r.ResultCount}), source: -1}, true
			}
		case craftShapeless:
			if r := &s.shapeless[ref.index]; shapelessFits(r, cells) {
				return craftHit{id: r.ID, result: RecipeResult(r.ID, protocol.ItemStack{ItemID: r.ResultID, Count: r.ResultCount}), source: -1}, true
			}
		case craftTransmute:
			r := &s.transmute[ref.index]
			if result, ok := r.result(cells, filled); ok {
				return craftHit{id: r.ID, result: result, source: -1}, true
			}
		case craftDye:
			r := &s.dye[ref.index]
			if result, ok := r.result(cells, filled); ok {
				return craftHit{id: r.ID, result: result, source: -1}, true
			}
		case craftImbue:
			r := &s.imbue[ref.index]
			if result, ok := r.result(cells, filled); ok {
				return craftHit{id: r.ID, result: result, source: -1}, true
			}
		case craftSpecial:
			if filled < 2 {
				continue
			}
			if hit, ok := s.special[ref.index].hit(cells); ok {
				return hit, true
			}
		}
	}
	if id, result, ok := stewResult(cells); ok {
		return craftHit{id: id, result: result, source: -1}, true
	}
	return craftHit{}, false
}

// CraftingDisplayOf returns the crafting recipe a recipe book display ID names, or nil: IDs number every recipe kind's displays, so a cooking or smithing ID reads as none.
func CraftingDisplayOf(id int32) *CraftingDisplay {
	set := recipes()
	if i, ok := set.displayByID[id]; ok {
		return &set.displays[i]
	}
	return nil
}

// CraftingDisplayOfName returns the crafting recipe a player file's recipeBook lists under the name, or nil when no such recipe has a display.
func CraftingDisplayOfName(name string) *CraftingDisplay {
	set := recipes()
	if i, ok := set.displayByName[name]; ok {
		return &set.displays[i]
	}
	return nil
}

// FurnaceDisplayOf returns the cooking recipe a recipe book display ID names, or nil.
func FurnaceDisplayOf(id int32) *FurnaceDisplay {
	set := recipes()
	if i, ok := set.furnaceByID[id]; ok {
		return &set.furnaces[i]
	}
	return nil
}

// FurnaceDisplayOfName returns the cooking recipe a player file's recipeBook lists under the name, or nil.
func FurnaceDisplayOfName(name string) *FurnaceDisplay {
	set := recipes()
	if i, ok := set.furnaceByName[name]; ok {
		return &set.furnaces[i]
	}
	return nil
}

// StonecutterDisplayOfName returns a stonecutting recipe's display, or nil.
func StonecutterDisplayOfName(name string) *StonecutterDisplay {
	set := recipes()
	if i, ok := set.stonecutterByName[name]; ok {
		return &set.stonecutters[i]
	}
	return nil
}

// SmithingDisplayOfName returns a smithing recipe's display, or nil.
func SmithingDisplayOfName(name string) *SmithingDisplay {
	set := recipes()
	if i, ok := set.smithingByName[name]; ok {
		return &set.smithingDisplays[i]
	}
	return nil
}

// LearnableRecipes returns the non-special recipes in names, or false if any name is unregistered.
func LearnableRecipes(names []string) ([]string, bool) {
	set := recipes()
	var learnable []string
	for _, name := range names {
		canLearn, ok := set.learnable[name]
		if !ok {
			return nil, false
		}
		if canLearn {
			learnable = append(learnable, name)
		}
	}
	return learnable, true
}

// RecipeDisplayIDOfName returns the display ID of a recipe by name, false for a name no display carries.
func RecipeDisplayIDOfName(name string) (int32, bool) {
	if d := CraftingDisplayOfName(name); d != nil {
		return d.ID, true
	}
	if d := FurnaceDisplayOfName(name); d != nil {
		return d.ID, true
	}
	if d := StonecutterDisplayOfName(name); d != nil {
		return d.ID, true
	}
	if d := SmithingDisplayOfName(name); d != nil {
		return d.ID, true
	}
	return 0, false
}

// ShapedPatternFits reports whether a shrunk shaped recipe lies in the grid unrotated, mirrored or not, with every cell outside it empty.
func ShapedPatternFits(width, height int32, pattern []Ingredient, cells []protocol.ItemStack, gridWidth int32) bool {
	return shapedFits(&ShapedRecipe{Width: width, Height: height, Pattern: pattern}, cells, gridWidth)
}

// ShapelessIngredientsFit reports whether the grid holds exactly the shapeless ingredients, one option list each, in any arrangement.
func ShapelessIngredientsFit(ingredients []Ingredient, cells []protocol.ItemStack) bool {
	return shapelessFits(&ShapelessRecipe{Ingredients: ingredients}, cells)
}

type gridBox struct{ x, y, w, h int8 }

func gridBoxOf(cells []protocol.ItemStack, width int32) gridBox {
	height := int32(len(cells)) / width
	minX, minY, maxX, maxY := width, height, int32(-1), int32(-1)
	for y := range height {
		for x := range width {
			if !cells[y*width+x].Empty() {
				minX, minY, maxX, maxY = min(minX, x), min(minY, y), max(maxX, x), max(maxY, y)
			}
		}
	}
	if maxX < 0 {
		return gridBox{}
	}
	return gridBox{int8(minX), int8(minY), int8(maxX - minX + 1), int8(maxY - minY + 1)}
}

func shapedFits(recipe *ShapedRecipe, cells []protocol.ItemStack, width int32) bool {
	return shapedIn(recipe, symmetric(recipe), cells, width, gridBoxOf(cells, width))
}

func symmetric(recipe *ShapedRecipe) bool {
	for y := range recipe.Height {
		for x := range recipe.Width / 2 {
			row := recipe.Pattern[y*recipe.Width : (y+1)*recipe.Width]
			if !slices.Equal(row[x], row[recipe.Width-1-x]) {
				return false
			}
		}
	}
	return true
}

func shapedIn(recipe *ShapedRecipe, symmetric bool, cells []protocol.ItemStack, width int32, grid gridBox) bool {
	if int32(grid.w) != recipe.Width || int32(grid.h) != recipe.Height {
		return false
	}
	column, row := int32(grid.x), int32(grid.y)
	return shapedAt(recipe, cells, width, column, row, false) || !symmetric && shapedAt(recipe, cells, width, column, row, true)
}

func shapedAt(recipe *ShapedRecipe, cells []protocol.ItemStack, width, column, row int32, mirror bool) bool {
	height := int32(len(cells)) / width
	for y := range height {
		for x := range width {
			patternX, patternY := x-column, y-row
			if patternX < 0 || patternX >= recipe.Width || patternY < 0 || patternY >= recipe.Height {
				if !cells[y*width+x].Empty() {
					return false
				}
				continue
			}
			if mirror {
				patternX = recipe.Width - 1 - patternX
			}
			ingredient := recipe.Pattern[patternY*recipe.Width+patternX]
			cell := &cells[y*width+x]
			if len(ingredient) == 0 {
				if !cell.Empty() {
					return false
				}
				continue
			}
			if cell.Empty() || !slices.Contains(ingredient, cell.ItemID) {
				return false
			}
		}
	}
	return true
}

func shapelessFits(recipe *ShapelessRecipe, cells []protocol.ItemStack) bool {
	var filled [9]int
	n := 0
	for i := range cells {
		if cells[i].Empty() {
			continue
		}
		if n == len(filled) {
			return false
		}
		filled[n] = i
		n++
	}
	if n != len(recipe.Ingredients) {
		return false
	}
	var matched [9]int
	for i := range matched {
		matched[i] = -1
	}
	for _, cell := range filled[:n] {
		var tried [9]bool
		if !pairCell(recipe, cells, cell, &matched, &tried) {
			return false
		}
	}
	return true
}

func pairCell(recipe *ShapelessRecipe, cells []protocol.ItemStack, cell int, matched *[9]int, tried *[9]bool) bool {
	for i, ingredient := range recipe.Ingredients {
		if tried[i] || !slices.Contains(ingredient, cells[cell].ItemID) {
			continue
		}
		tried[i] = true
		if matched[i] < 0 || pairCell(recipe, cells, matched[i], matched, tried) {
			matched[i] = cell
			return true
		}
	}
	return false
}

// CookingMatch returns the recipe a stack cooks under for a block entity kind (smelting, blasting, smoking or campfire), or nil; a kind cooking none of the four falls back to smelting.
func CookingMatch(kind string, stack protocol.ItemStack) *CookingRecipe {
	return CookingMatchCached(kind, stack, nil)
}

// CookingMatchCached is CookingMatch for a block entity's own check: the recipe that last matched, kept in *last, wins over an earlier match while it still takes the stack.
func CookingMatchCached(kind string, stack protocol.ItemStack, last *string) *CookingRecipe {
	if stack.Empty() {
		return nil
	}
	set := recipes()
	k := cookingKindOf(kind)
	if stack.ItemID < 0 || int(stack.ItemID) >= len(set.cookingByItem[k]) {
		return nil
	}
	i := set.cookingByItem[k][stack.ItemID]
	if i < 0 {
		return nil
	}
	if last != nil {
		if *last != "" && set.cooking[k][i].ID != *last {
			if j, ok := set.cookingByID[k][*last]; ok {
				if _, later := set.cookingLater[k][laterMatch{stack.ItemID, j}]; later {
					return &set.cooking[k][j]
				}
			}
		}
		*last = set.cooking[k][i].ID
	}
	return &set.cooking[k][i]
}

// CookingRecipeByID returns a cooking kind's recipe by the id a RecipesUsed compound keys it by, or false.
func CookingRecipeByID(kind, id string) (*CookingRecipe, bool) {
	set := recipes()
	k := cookingKindOf(kind)
	if i, ok := set.cookingByID[k][id]; ok {
		return &set.cooking[k][i], true
	}
	return nil, false
}

func cookingKindOf(kind string) int {
	switch kind {
	case "minecraft:blast_furnace":
		return CookingBlasting
	case "minecraft:smoker":
		return CookingSmoking
	case "minecraft:campfire":
		return CookingCampfire
	}
	return CookingSmelting
}

// SmeltingResult returns what a stack smelts into, or nothing.
func SmeltingResult(stack protocol.ItemStack) protocol.ItemStack {
	recipe := SmeltingMatch(stack)
	if recipe == nil {
		return protocol.ItemStack{}
	}
	return CookingResult(recipe)
}

// SmeltingMatch returns the smelting recipe a stack smelts under, or nil when there is none.
func SmeltingMatch(stack protocol.ItemStack) *CookingRecipe {
	return CookingMatch("minecraft:furnace", stack)
}

// SmeltingRecipeByID returns the smelting recipe by the id a furnace's RecipesUsed keys it by, or false.
func SmeltingRecipeByID(id string) (*CookingRecipe, bool) {
	return CookingRecipeByID("minecraft:furnace", id)
}

// BrewingMatch returns the recipe that brews the bottle with the reagent, or nil.
func BrewingMatch(bottle, reagent protocol.ItemStack) *BrewingRecipe {
	if bottle.Empty() || reagent.Empty() {
		return nil
	}
	contents, ok := bottle.PotionContentsOf()
	if !ok {
		contents.Potion = -2
	}
	table := recipes().brewing
	for i := range table {
		r := &table[i]
		if r.InputPotion == nil && r.Potion != -1 && r.Potion != contents.Potion {
			continue
		}
		if !slices.Contains(r.Input, bottle.ItemID) || !slices.Contains(r.Reagent, reagent.ItemID) {
			continue
		}
		if r.InputPotion != nil && !r.InputPotion(bottle) {
			continue
		}
		if r.ReagentPotion != nil && !r.ReagentPotion(reagent) {
			continue
		}
		return r
	}
	return nil
}

// BrewingResult returns what one brew of the recipe produces.
func BrewingResult(r *BrewingRecipe) protocol.ItemStack {
	count := r.ResultCount
	if count == 0 {
		count = 1
	}
	brewed := protocol.ItemStack{ItemID: r.ResultID, Count: count}
	if r.ResultPotion >= 0 {
		brewed.SetPotion(r.ResultPotion)
	}
	brewed = RecipeResult(r.ID, brewed)
	if !ValidStackTemplate(brewed) {
		return protocol.ItemStack{}
	}
	return brewed
}

// ItemInPropertySet reports whether a recipe property set (the recipe book filters, which smithing slots accept by) holds the item.
func ItemInPropertySet(set string, item int32) bool {
	for _, s := range recipes().propertySets {
		if s.Name == set {
			return slices.Contains(s.Items, item)
		}
	}
	return false
}

// SmithingResult returns the smithing result slot's stack, nothing when no recipe takes the inputs or the trim is one the base already wears.
func SmithingResult(template, base, addition protocol.ItemStack) protocol.ItemStack {
	_, result := SmithingMatch(template, base, addition)
	return result
}

// SmithingMatch returns the ID of the smithing recipe that takes the three inputs and its result; the ID is set even when the result is empty because the trim is one the base already wears, and empty when no recipe takes them.
func SmithingMatch(template, base, addition protocol.ItemStack) (string, protocol.ItemStack) {
	set := recipes()
	for i := range set.smithing {
		recipe := &set.smithing[i]
		if !smithingFits(recipe.Template, template) ||
			!smithingFits(recipe.Base, base) || !smithingFits(recipe.Addition, addition) {
			continue
		}
		return recipe.ID, resultFrom(recipe.ID, base, recipe.ResultID, recipe.ResultCount)
	}
	for i := range set.trim {
		recipe := &set.trim[i]
		if !smithingFits(recipe.Template, template) ||
			!smithingFits(recipe.Base, base) || !smithingFits(recipe.Addition, addition) {
			continue
		}
		material, ok := StackTrimMaterial(addition)
		if !ok {
			return recipe.ID, protocol.ItemStack{}
		}
		trimmed := base
		trimmed.Count = 1
		trimmed.Raw = slices.Clone(base.Raw)
		if m, pattern, ok := trimmed.TrimOf(); ok && m == material && pattern == recipe.Pattern {
			return recipe.ID, protocol.ItemStack{}
		}
		trimmed.SetTrim(material, recipe.Pattern)
		return recipe.ID, trimmed
	}
	return "", protocol.ItemStack{}
}

func smithingFits(ingredient Ingredient, stack protocol.ItemStack) bool {
	if ingredient == nil {
		return stack.Empty()
	}
	return slices.Contains(ingredient, stack.ItemID)
}

// StonecutterDisplayOf returns the stonecutting display of id, or nil.
func StonecutterDisplayOf(id int32) *StonecutterDisplay {
	set := recipes()
	if i, ok := set.stonecutterByID[id]; ok {
		return &set.stonecutters[i]
	}
	return nil
}

// SmithingDisplayOf returns the smithing display of id, or nil.
func SmithingDisplayOf(id int32) *SmithingDisplay {
	set := recipes()
	if i, ok := set.smithingByID[id]; ok {
		return &set.smithingDisplays[i]
	}
	return nil
}
