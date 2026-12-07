package datapack

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func specialBase(id string, o obj) (registry.CraftingDisplay, string) {
	category := bookCategory(o, "misc")
	categoryID, ok := craftingCategories[category]
	if !ok {
		fail("unknown crafting category %q", category)
	}
	return registry.CraftingDisplay{Name: id, Category: categoryID, Notify: flag(o, "show_notification", true)}, bookGroup(o)
}

func materialCount(o obj) (lo, hi int32) {
	v, ok := o["material_count"]
	if !ok {
		return 1, 1
	}
	if f, isNum := num(v); isNum {
		lo, hi = int32(int64(f)), int32(int64(f))
	} else {
		r := object(v, "material_count")
		lo, hi = int32(int64(requireNum(r, "min"))), int32(int64(requireNum(r, "max")))
	}
	if lo < 1 || hi > 8 || lo > hi {
		fail("material_count must be within 1 to 8, with min at most max")
	}
	return lo, hi
}

func (decoder ResourceDecoder) transmuteRecipe(id string, o obj, into *registry.PackRecipes) registry.PackTransmute {
	display, group := specialBase(id, o)
	input, material := decoder.recipeIngredient(required(o, "input")), decoder.recipeIngredient(required(o, "material"))
	lo, hi := materialCount(o)
	item, count, patch := decoder.resultTemplate(required(o, "result"), false)
	keepResult(into, id, patch)
	add := flag(o, "add_material_count_to_result", false)
	recipe := registry.PackTransmute{
		ID: id, Input: input.Items, Material: material.Items, MinMaterial: lo, MaxMaterial: hi,
		ResultID: item, ResultCount: count, AddMaterialCount: add,
		GroupName: group,
	}
	display.ResultID, display.ResultCount = item, count
	display.Squares = []registry.BookIngredient{bookSquare(input)}
	display.Items = []registry.Ingredient{input.Items}
	for range hi {
		display.Squares = append(display.Squares, bookSquare(material))
		display.Items = append(display.Items, material.Items)
	}
	slots := []registry.BookSlot{{Kind: registry.BookSlotIngredient, Ingredient: bookSquare(input)}}
	for materials := lo; materials <= hi; materials++ {
		slots = append(slots, registry.BookSlot{Kind: registry.BookSlotIngredient, Ingredient: bookSquare(material)})
		size := count
		if add {
			size += materials
		}
		result := registry.BookSlot{Kind: registry.BookSlotStack, ItemID: item, Count: size}
		if item == 0 {
			result = registry.BookSlot{Kind: registry.BookSlotComposite}
			for _, kept := range input.Items {
				result.Children = append(result.Children, registry.BookSlot{Kind: registry.BookSlotStack, ItemID: kept, Count: size})
			}
		}
		entry := display
		entry.Slots = &registry.CraftingSlots{Squares: append([]registry.BookSlot(nil), slots...), Result: result}
		recipe.Displays = append(recipe.Displays, entry)
	}
	return recipe
}

func (decoder ResourceDecoder) dyeRecipe(id string, o obj, into *registry.PackRecipes) registry.PackDye {
	display, group := specialBase(id, o)
	target, dye := decoder.recipeIngredient(required(o, "target")), decoder.recipeIngredient(required(o, "dye"))
	item, count, patch := decoder.recipeResult(o)
	keepResult(into, id, patch)
	display.ResultID, display.ResultCount = item, count
	display.Squares = []registry.BookIngredient{bookSquare(target), bookSquare(dye)}
	display.Items = []registry.Ingredient{target.Items, dye.Items}
	targetSlot := registry.BookSlot{Kind: registry.BookSlotIngredient, Ingredient: bookSquare(target)}
	dyeSlot := registry.BookSlot{
		Kind: registry.BookSlotComponent, Component: protocol.DataComponentDye,
		Children: []registry.BookSlot{{Kind: registry.BookSlotIngredient, Ingredient: bookSquare(dye)}},
	}
	display.Slots = &registry.CraftingSlots{
		Squares: []registry.BookSlot{targetSlot, dyeSlot},
		Result:  registry.BookSlot{Kind: registry.BookSlotDyed, Children: []registry.BookSlot{dyeSlot, targetSlot}},
	}
	return registry.PackDye{
		ID: id, Target: target.Items, Dye: dye.Items, ResultID: item, ResultCount: count,
		Displays: []registry.CraftingDisplay{display}, GroupName: group,
	}
}

func (decoder ResourceDecoder) resultOf(id string, o obj, into *registry.PackRecipes, needID bool) (item, count int32) {
	var patch []registry.ResultComponent
	item, count, patch = decoder.resultTemplate(required(o, "result"), needID)
	keepResult(into, id, patch)
	return item, count
}

func generationBounds(o obj) (min, max int32) {
	v, ok := o["allowed_generations"]
	if !ok {
		return 0, 1
	}
	if f, isNum := num(v); isNum {
		n := int32(int64(f))
		if n < 0 || n > 2 {
			fail("allowed_generations must be within 0 to 2")
		}
		return n, n
	}
	r := object(v, "allowed_generations")
	min, max = int32(int64(requireNum(r, "min"))), int32(int64(requireNum(r, "max")))
	if min < 0 || max > 2 || min > max {
		fail("allowed_generations must be within 0 to 2, with min at most max")
	}
	return min, max
}

func (decoder ResourceDecoder) potRecipe(id string, o obj, into *registry.PackRecipes) registry.SpecialRecipe {
	item, count := decoder.resultOf(id, o, into, true)
	return registry.SpecialRecipe{
		ID: id, Kind: registry.SpecialPot, ResultID: item, ResultCount: count,
		Back: decoder.recipeIngredient(required(o, "back")).Items, Left: decoder.recipeIngredient(required(o, "left")).Items,
		Right: decoder.recipeIngredient(required(o, "right")).Items, Front: decoder.recipeIngredient(required(o, "front")).Items,
	}
}

func (decoder ResourceDecoder) bookRecipe(id string, o obj, into *registry.PackRecipes) registry.SpecialRecipe {
	source := decoder.recipeIngredient(required(o, "source")).Items
	material := decoder.recipeIngredient(required(o, "material")).Items
	lo, hi := generationBounds(o)
	item, count := decoder.resultOf(id, o, into, true)
	return registry.SpecialRecipe{
		ID: id, Kind: registry.SpecialBook, ResultID: item, ResultCount: count, GenMin: lo, GenMax: hi,
		Source: source, Material: material,
	}
}

func (decoder ResourceDecoder) mapRecipe(id string, o obj, into *registry.PackRecipes) registry.SpecialRecipe {
	item, count := decoder.resultOf(id, o, into, false)
	return registry.SpecialRecipe{
		ID: id, Kind: registry.SpecialMap, ResultID: item, ResultCount: count,
		Map: decoder.recipeIngredient(required(o, "map")).Items, Material: decoder.recipeIngredient(required(o, "material")).Items,
	}
}

func (decoder ResourceDecoder) rocketRecipe(id string, o obj, into *registry.PackRecipes) registry.SpecialRecipe {
	item, count := decoder.resultOf(id, o, into, true)
	return registry.SpecialRecipe{
		ID: id, Kind: registry.SpecialRocket, ResultID: item, ResultCount: count,
		Shell: decoder.recipeIngredient(required(o, "shell")).Items, Fuel: decoder.recipeIngredient(required(o, "fuel")).Items,
		Star: decoder.recipeIngredient(required(o, "star")).Items,
	}
}

func (decoder ResourceDecoder) starRecipe(id string, o obj, into *registry.PackRecipes) registry.SpecialRecipe {
	item, count := decoder.resultOf(id, o, into, true)
	recipe := registry.SpecialRecipe{
		ID: id, Kind: registry.SpecialStar, ResultID: item, ResultCount: count,
		Trail: decoder.recipeIngredient(required(o, "trail")).Items, Twinkle: decoder.recipeIngredient(required(o, "twinkle")).Items,
		Fuel: decoder.recipeIngredient(required(o, "fuel")).Items, Dye: decoder.recipeIngredient(required(o, "dye")).Items,
	}
	names := [5]string{"small_ball", "large_ball", "star", "creeper", "burst"}
	for key, v := range object(required(o, "shapes"), "shapes") {
		i := -1
		for n, name := range names {
			if name == key {
				i = n
				break
			}
		}
		if i < 0 {
			fail("unknown firework shape %s", key)
		}
		recipe.Shapes[i] = decoder.recipeIngredient(v).Items
	}
	return recipe
}

func (decoder ResourceDecoder) fadeRecipe(id string, o obj, into *registry.PackRecipes) registry.SpecialRecipe {
	item, count := decoder.resultOf(id, o, into, true)
	return registry.SpecialRecipe{
		ID: id, Kind: registry.SpecialFade, ResultID: item, ResultCount: count,
		Target: decoder.recipeIngredient(required(o, "target")).Items, Dye: decoder.recipeIngredient(required(o, "dye")).Items,
	}
}

func (decoder ResourceDecoder) bannerRecipe(id string, o obj, into *registry.PackRecipes) registry.SpecialRecipe {
	item, count := decoder.resultOf(id, o, into, true)
	return registry.SpecialRecipe{
		ID: id, Kind: registry.SpecialBanner, ResultID: item, ResultCount: count,
		Banner: decoder.recipeIngredient(required(o, "banner")).Items,
	}
}

func (decoder ResourceDecoder) shieldRecipe(id string, o obj, into *registry.PackRecipes) registry.SpecialRecipe {
	item, count := decoder.resultOf(id, o, into, true)
	return registry.SpecialRecipe{
		ID: id, Kind: registry.SpecialShield, ResultID: item, ResultCount: count,
		Banner: decoder.recipeIngredient(required(o, "banner")).Items, Target: decoder.recipeIngredient(required(o, "target")).Items,
	}
}

func (decoder ResourceDecoder) imbueRecipe(id string, o obj, into *registry.PackRecipes) registry.PackImbue {
	display, group := specialBase(id, o)
	source, material := decoder.recipeIngredient(required(o, "source")), decoder.recipeIngredient(required(o, "material"))
	item, count, patch := decoder.recipeResult(o)
	keepResult(into, id, patch)
	display.ResultID, display.ResultCount = item, count
	display.Shaped, display.Width, display.Height = true, 3, 3
	slots := &registry.CraftingSlots{}
	for i := range 9 {
		ing := material
		slot := registry.BookSlot{Kind: registry.BookSlotIngredient, Ingredient: bookSquare(material)}
		if i == 4 {
			ing = source
			slot = registry.BookSlot{Kind: registry.BookSlotPotion, Children: []registry.BookSlot{
				{Kind: registry.BookSlotIngredient, Ingredient: bookSquare(source)},
			}}
		}
		display.Squares = append(display.Squares, bookSquare(ing))
		display.Items = append(display.Items, ing.Items)
		slots.Squares = append(slots.Squares, slot)
	}
	slots.Result = registry.BookSlot{Kind: registry.BookSlotPotion, Children: []registry.BookSlot{
		{Kind: registry.BookSlotStack, ItemID: item, Count: count},
	}}
	display.Slots = slots
	return registry.PackImbue{
		ID: id, Source: source.Items, Material: material.Items, ResultID: item, ResultCount: count,
		Displays: []registry.CraftingDisplay{display}, GroupName: group,
	}
}
