package datapack

import (
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func (decoder ResourceDecoder) brewingRecipe(id string, o obj, into *registry.PackRecipes) registry.BrewingRecipe {
	input, inputPotion := decoder.potionIngredient(required(o, "input"), "brewing input")
	reagent, reagentPotion := decoder.potionIngredient(required(o, "reagent"), "brewing reagent")
	result, count, patch := decoder.resultTemplate(required(o, "output"), true)
	keepResult(into, id, patch)
	return registry.BrewingRecipe{
		ID:            id,
		Input:         input,
		Potion:        -1,
		Reagent:       reagent,
		ResultID:      result,
		ResultCount:   count,
		ResultPotion:  -1,
		InputPotion:   inputPotion,
		ReagentPotion: reagentPotion,
	}
}

func (decoder ResourceDecoder) potionIngredient(v any, what string) (registry.Ingredient, registry.PotionPredicate) {
	o := object(v, what)
	unknownKeys(o, what, "item", "potion_contents")
	items := decoder.recipeIngredient(required(o, "item")).Items
	raw, ok := o["potion_contents"]
	if !ok {
		return items, nil
	}
	predicate := object(raw, what+".potion_contents")
	unknownKeys(predicate, what+".potion_contents", "potions", "effects")
	if potions, ok := predicate["potions"]; ok {
		for _, name := range holderSet(potions, "potion", decoder.tags.PotionTagMembers) {
			recipePotion(name)
		}
	}
	tag, n, err := nbt.ParseValueTag(snbt(predicate))
	if err != nil || n == 0 {
		fail("Failed to read %s.potion_contents", what)
	}
	compound, ok := nbt.CompoundView(tag)
	if !ok {
		fail("%s.potion_contents is not an object", what)
	}
	test, ok := decoder.tags.DecodePotionPredicate(compound)
	if !ok {
		fail("Failed to decode %s.potion_contents", what)
	}
	return items, test
}

func recipePotion(name string) int32 {
	id, ok := registry.PotionID(registry.Qualify(name))
	if !ok {
		fail("unknown potion %s", name)
	}
	return id
}
