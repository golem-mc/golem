package registry

import "github.com/golem-mc/golem/internal/protocol"

const fireworkShapeSmallBall = 0

type craftHit struct {
	id     string
	result protocol.ItemStack
	source int
}

func (r *SpecialRecipe) hit(cells []protocol.ItemStack) (craftHit, bool) {
	result, source, ok := r.assemble(cells)
	if !ok || result.Empty() {
		return craftHit{}, false
	}
	return craftHit{id: r.ID, result: result, source: source}, true
}

func (r *SpecialRecipe) assemble(cells []protocol.ItemStack) (protocol.ItemStack, int, bool) {
	switch r.Kind {
	case SpecialRocket:
		result, ok := r.rocket(cells)
		return result, -1, ok
	case SpecialStar:
		result, ok := r.star(cells)
		return result, -1, ok
	case SpecialFade:
		result, ok := r.fade(cells)
		return result, -1, ok
	case SpecialShield:
		result, ok := r.shield(cells)
		return result, -1, ok
	case SpecialBanner:
		return r.duplicateBanner(cells)
	case SpecialBook:
		return r.book(cells)
	case SpecialMap:
		result, ok := r.extendMap(cells)
		return result, -1, ok
	case SpecialPot:
		result, ok := r.pot(cells)
		return result, -1, ok
	case SpecialRepair:
		result, ok := repairItem(cells)
		return result, -1, ok
	default:
		return protocol.ItemStack{}, -1, false
	}
}

func (r *SpecialRecipe) rocket(cells []protocol.ItemStack) (protocol.ItemStack, bool) {
	hasShell := false
	fuel := int32(0)
	var explosions []protocol.FireworkExplosion
	for _, cell := range cells {
		switch {
		case cell.Empty():
		case ingredientFits(r.Shell, cell):
			if hasShell {
				return protocol.ItemStack{}, false
			}
			hasShell = true
		case ingredientFits(r.Fuel, cell):
			if fuel++; fuel > 3 {
				return protocol.ItemStack{}, false
			}
		case ingredientFits(r.Star, cell):
			if e, ok := cell.FireworkExplosionOf(); ok {
				explosions = append(explosions, e)
			}
		default:
			return protocol.ItemStack{}, false
		}
	}
	if !hasShell || fuel < 1 {
		return protocol.ItemStack{}, false
	}
	result := RecipeResult(r.ID, protocol.ItemStack{ItemID: r.ResultID, Count: r.ResultCount})
	if fuel != 1 || len(explosions) > 0 {
		result.SetRaw(protocol.FireworksRawComponent(fuel, explosions))
	}
	return result, true
}

func (r *SpecialRecipe) shapeOf(item int32) (int32, bool) {
	cell := protocol.ItemStack{ItemID: item, Count: 1}
	for shape := 1; shape < len(r.Shapes); shape++ {
		if ingredientFits(r.Shapes[shape], cell) {
			return int32(shape), true
		}
	}
	if ingredientFits(r.Shapes[0], cell) {
		return fireworkShapeSmallBall, true
	}
	return 0, false
}

func (r *SpecialRecipe) dyeColour(cell protocol.ItemStack) (int32, bool) {
	if !ingredientFits(r.Dye, cell) {
		return 0, false
	}
	colour, ok := StackDyeColour(cell)
	if !ok {
		return 0, false
	}
	return FireworkDyeColour(int(colour)), true
}

func (r *SpecialRecipe) star(cells []protocol.ItemStack) (protocol.ItemStack, bool) {
	var hasFuel, hasShape, hasTrail, hasTwinkle bool
	explosion := protocol.FireworkExplosion{Shape: fireworkShapeSmallBall}
	for _, cell := range cells {
		if cell.Empty() {
			continue
		}
		shape, isShape := r.shapeOf(cell.ItemID)
		var seen *bool
		switch {
		case ingredientFits(r.Twinkle, cell):
			seen = &hasTwinkle
		case ingredientFits(r.Trail, cell):
			seen = &hasTrail
		case ingredientFits(r.Fuel, cell):
			seen = &hasFuel
		default:
			if colour, isDye := r.dyeColour(cell); isDye {
				explosion.Colors = append(explosion.Colors, colour)
				continue
			}
			if !isShape {
				return protocol.ItemStack{}, false
			}
			seen = &hasShape
			explosion.Shape = shape
		}
		if *seen {
			return protocol.ItemStack{}, false
		}
		*seen = true
	}
	if !hasFuel || len(explosion.Colors) == 0 {
		return protocol.ItemStack{}, false
	}
	explosion.Trail, explosion.Twinkle = hasTrail, hasTwinkle
	result := RecipeResult(r.ID, protocol.ItemStack{ItemID: r.ResultID, Count: r.ResultCount})
	result.SetRaw(explosion.RawComponent())
	return result, true
}

func (r *SpecialRecipe) fade(cells []protocol.ItemStack) (protocol.ItemStack, bool) {
	var target protocol.ItemStack
	var colours []int32
	for _, cell := range cells {
		if cell.Empty() {
			continue
		}
		if colour, isDye := r.dyeColour(cell); isDye {
			colours = append(colours, colour)
			continue
		}
		if !ingredientFits(r.Target, cell) || !target.Empty() {
			return protocol.ItemStack{}, false
		}
		target = cell
	}
	if target.Empty() || len(colours) == 0 {
		return protocol.ItemStack{}, false
	}
	explosion, _ := target.FireworkExplosionOf()
	explosion.FadeColors = colours
	result := resultFrom(r.ID, target, r.ResultID, r.ResultCount)
	result.SetRaw(explosion.RawComponent())
	return result, true
}

func (r *SpecialRecipe) shield(cells []protocol.ItemStack) (protocol.ItemStack, bool) {
	i, j, ok := gridPair(cells)
	if !ok {
		return protocol.ItemStack{}, false
	}
	banner, target := cells[i], cells[j]
	if _, isBanner := bannerColor(banner.ItemID); !isBanner || !ingredientFits(r.Banner, banner) {
		banner, target = target, banner
	}
	dye, ok := bannerColor(banner.ItemID)
	if !ok || !ingredientFits(r.Banner, banner) || !ingredientFits(r.Target, target) || bannerPatternCount(target) > 0 {
		return protocol.ItemStack{}, false
	}
	result := resultFrom(r.ID, target, r.ResultID, r.ResultCount)
	if layers, _ := banner.BannerPatternsOf(); len(layers) > 0 {
		result.SetBannerPatterns(layers)
	}
	result.SetBaseColor(dye)
	return result, true
}

func (r *SpecialRecipe) duplicateBanner(cells []protocol.ItemStack) (protocol.ItemStack, int, bool) {
	i, j, ok := gridPair(cells)
	if !ok {
		return protocol.ItemStack{}, -1, false
	}
	stacks, at := [2]protocol.ItemStack{cells[i], cells[j]}, [2]int{i, j}
	if !ingredientFits(r.Banner, stacks[0]) || !ingredientFits(r.Banner, stacks[1]) {
		return protocol.ItemStack{}, -1, false
	}
	c0, b0 := bannerColor(stacks[0].ItemID)
	c1, b1 := bannerColor(stacks[1].ItemID)
	first, second := bannerPatternCount(stacks[0]), bannerPatternCount(stacks[1])
	if !b0 || !b1 || c0 != c1 || first > 6 || second > 6 || (first > 0) == (second > 0) {
		return protocol.ItemStack{}, -1, false
	}
	which := 0
	if second > 0 {
		which = 1
	}
	return resultFrom(r.ID, stacks[which], r.ResultID, r.ResultCount), at[which], true
}

func (r *SpecialRecipe) book(cells []protocol.ItemStack) (protocol.ItemStack, int, bool) {
	copies := int32(0)
	sourceCell := -1
	var source protocol.ItemStack
	for i, cell := range cells {
		switch {
		case cell.Empty():
		case ingredientFits(r.Source, cell):
			book, has := cell.WrittenBookOf()
			if !has || book.Generation < r.GenMin || book.Generation > r.GenMax || sourceCell >= 0 {
				return protocol.ItemStack{}, -1, false
			}
			sourceCell = i
			source = cell
		case ingredientFits(r.Material, cell):
			copies++
		default:
			return protocol.ItemStack{}, -1, false
		}
	}
	if sourceCell < 0 || copies == 0 {
		return protocol.ItemStack{}, -1, false
	}
	result := resultFrom(r.ID, source, r.ResultID, r.ResultCount+copies-1)
	book, ok := result.WrittenBookOf()
	if !ok {
		return protocol.ItemStack{}, -1, false
	}
	book.Generation++
	if !result.SetWrittenBook(book) {
		return protocol.ItemStack{}, -1, false
	}
	return result, sourceCell, true
}

func (r *SpecialRecipe) extendMap(cells []protocol.ItemStack) (protocol.ItemStack, bool) {
	const centre = 4
	if len(cells) != 9 || !ingredientFits(r.Map, cells[centre]) {
		return protocol.ItemStack{}, false
	}
	for i, cell := range cells {
		if i != centre && !ingredientFits(r.Material, cell) {
			return protocol.ItemStack{}, false
		}
	}
	result := resultFrom(r.ID, cells[centre], r.ResultID, r.ResultCount)
	result.SetMapPostProcessing(protocol.MapPostProcessingScale)
	return result, true
}

func (r *SpecialRecipe) pot(cells []protocol.ItemStack) (protocol.ItemStack, bool) {
	if len(cells) != 9 {
		return protocol.ItemStack{}, false
	}
	at := [4]int{1, 3, 5, 7}
	ings := [4]Ingredient{r.Back, r.Left, r.Right, r.Front}
	var sides [4]protocol.ItemStack
	for i, cell := range at {
		if !ingredientFits(ings[i], cells[cell]) {
			return protocol.ItemStack{}, false
		}
		sides[i] = cells[cell]
		sides[i].Count = 1
	}
	filled := 0
	for _, cell := range cells {
		if !cell.Empty() {
			filled++
		}
	}
	if filled != 4 {
		return protocol.ItemStack{}, false
	}
	result := RecipeResult(r.ID, protocol.ItemStack{ItemID: r.ResultID, Count: r.ResultCount})
	if !result.SetPotDecorations(sides) {
		return protocol.ItemStack{}, false
	}
	return result, true
}

// FireworkDyeColour returns a dye's firework RGB colour in DyeNames order.
func FireworkDyeColour(dye int) int32 { return fireworkDyeColours[DyeNames[dye]] }
