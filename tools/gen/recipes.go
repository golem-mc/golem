package main

import (
	"fmt"
	"math"
	"path"
	"slices"
	"strings"

	"github.com/golem-mc/golem/tools/internal/gogen"
	"github.com/golem-mc/golem/tools/internal/vanilla"
)

func init() {
	register(generator{
		name: "recipes",
		doc:  "registry/recipes_gen.go: the crafting, cooking, smithing and brewing recipes with their ingredients expanded",
		run:  runRecipes,
	})
}

type recipeStewEffect struct {
	id       string
	duration int
}

func readStewEffect(file string, result obj) (*recipeStewEffect, error) {
	components, has := result.obj("components")
	if !has || len(components) == 0 {
		return nil, nil
	}
	if len(components) != 1 || !components.has("minecraft:suspicious_stew_effects") {
		return nil, fmt.Errorf("%s: unsupported result components: %v", file, components)
	}
	effects := components.list("minecraft:suspicious_stew_effects")
	if len(effects) != 1 {
		return nil, fmt.Errorf("%s: want one stew effect, got %d", file, len(effects))
	}
	effect := asObj(effects[0], "a stew effect")
	return &recipeStewEffect{effect.str("id"), effect.intOr("duration", 160)}, nil
}

var defaultCookTime = map[string]int{
	"minecraft:smelting":         200,
	"minecraft:blasting":         100,
	"minecraft:smoking":          100,
	"minecraft:campfire_cooking": 600,
}

var keptRecipes = []string{
	"minecraft:crafting_shaped", "minecraft:crafting_shapeless", "minecraft:crafting_imbue",
	"minecraft:crafting_transmute", "minecraft:crafting_dye",
	"minecraft:crafting_decorated_pot",
	"minecraft:crafting_special_bannerduplicate", "minecraft:crafting_special_bookcloning",
	"minecraft:crafting_special_firework_rocket", "minecraft:crafting_special_firework_star",
	"minecraft:crafting_special_firework_star_fade", "minecraft:crafting_special_mapextending",
	"minecraft:crafting_special_repairitem", "minecraft:crafting_special_shielddecoration",
	"minecraft:smelting", "minecraft:blasting", "minecraft:smoking", "minecraft:campfire_cooking",
	"minecraft:smithing_transform", "minecraft:smithing_trim", "minecraft:brewing",
}

type ingredientResolver struct{ itemTags }

type itemTags struct {
	items map[string]int
	dp    *vanilla.DataPack
}

func (r itemTags) itemID(name string) int {
	id, ok := r.items[name]
	if !ok {
		fail("no such item: %s", name)
	}
	return id
}

func (r itemTags) expandTag(name string, seen []string) []int {
	if slices.Contains(seen, name) {
		return nil
	}
	bare := strings.TrimPrefix(name, "#")
	bare = bare[strings.LastIndex(bare, ":")+1:]
	file := path.Join("minecraft/tags/item", bare+".json")
	b, err := dpRead(r.dp, file)
	if err != nil {
		fail("%v", err)
	}
	var ids []int
	for _, v := range decode(b, file).list("values") {
		value := asStr(v, "a tag value")
		if strings.HasPrefix(value, "#") {
			ids = append(ids, r.expandTag(value, append(slices.Clone(seen), name))...)
		} else {
			ids = append(ids, r.itemID(value))
		}
	}
	return ids
}

func (r itemTags) expand(value any) []int {
	switch v := value.(type) {
	case []any:
		var ids []int
		for _, x := range v {
			ids = append(ids, r.expand(x)...)
		}
		return ids
	case string:
		if strings.HasPrefix(v, "#") {
			return r.expandTag(v, nil)
		}
		return []int{r.itemID(v)}
	}
	fail("an item reference of a shape the generator does not read: %v", value)
	return nil
}

func sortedSet(ids []int) []int {
	out := slices.Clone(ids)
	slices.Sort(out)
	return slices.Compact(out)
}

func (r ingredientResolver) ingredient(value any) []int { return sortedSet(r.expand(value)) }

func (r ingredientResolver) optional(recipe obj, field string) []int {
	if !recipe.has(field) {
		return nil
	}
	return r.ingredient(recipe[field])
}

func goInts(ids []int) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprint(id)
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func ingredientLists(lists [][]int) string {
	parts := make([]string, len(lists))
	for i, ids := range lists {
		parts[i] = goInts(ids)
	}
	return strings.Join(parts, ", ")
}

func goField(ids []int, present bool) string {
	if !present {
		return "nil"
	}
	return "Ingredient" + goInts(ids)
}

type brewing struct {
	id                   string
	input, reagent       []int
	potion               int
	result, resultPotion int
}

func (r ingredientResolver) brewing(file, id string, recipe obj, potions map[string]int) brewing {
	input := asObj(recipe.field("input"), "a brewing input")
	reagent := asObj(recipe.field("reagent"), "a brewing reagent")
	output := asObj(recipe.field("output"), "a brewing output")
	contents, _ := input.obj("potion_contents")
	components, _ := output.obj("components")
	made, _ := components.obj("minecraft:potion_contents")
	if !keysAre(recipe, "type", "input", "reagent", "output") || !keysAre(input, "item", "potion_contents") ||
		!keysAre(contents, "potions") || !keysAre(reagent, "item") || !keysAre(output, "id", "components") ||
		!keysAre(components, "minecraft:potion_contents") || !keysAre(made, "potion") {
		fail("%s: a brewing recipe of a shape the table cannot carry", file)
	}
	potionID := func(name string) int {
		id, ok := potions[name]
		if !ok {
			fail("no such potion: %s", name)
		}
		return id
	}
	return brewing{id, r.ingredient(input["item"]), r.ingredient(reagent["item"]),
		potionID(contents.str("potions")), r.itemID(output.str("id")), potionID(made.str("potion"))}
}

type smithingIngredients struct {
	template, base, addition []int
	hasTemplate, hasAddition bool
}

type imbue struct {
	id               string
	source, material []int
	result, count    int
}

type transmute struct {
	id              string
	input, material []int
	lo, hi          int
	result, count   int
	addCount        bool
}
type dye struct {
	id            string
	target, dye   []int
	result, count int
}

func writeRewriting(f *gogen.File, imbues []imbue, transmutes []transmute, dyes []dye, specials []string) {
	f.WriteString("// ImbueRecipes holds every crafting_imbue recipe of the data pack.\n")
	f.WriteString("var ImbueRecipes = []ImbueRecipe{\n")
	for _, s := range imbues {
		f.Printf("\t{%q, Ingredient%s, Ingredient%s, %d, %d},\n", s.id, goInts(s.source), goInts(s.material), s.result, s.count)
	}
	f.WriteString("}\n\n")
	f.WriteString("// TransmuteRecipes holds every crafting_transmute recipe of the data pack.\n")
	f.WriteString("var TransmuteRecipes = []TransmuteRecipe{\n")
	for _, s := range transmutes {
		f.Printf("\t{%q, Ingredient%s, Ingredient%s, %d, %d, %d, %d, %t},\n", s.id, goInts(s.input), goInts(s.material), s.lo, s.hi, s.result, s.count, s.addCount)
	}
	f.WriteString("}\n\n")
	f.WriteString("// DyeRecipes holds every crafting_dye recipe of the data pack.\n")
	f.WriteString("var DyeRecipes = []DyeRecipe{\n")
	for _, s := range dyes {
		f.Printf("\t{%q, Ingredient%s, Ingredient%s, %d, %d},\n", s.id, goInts(s.target), goInts(s.dye), s.result, s.count)
	}
	f.WriteString("}\n\n")
	f.WriteString("// SpecialRecipes holds every crafting_decorated_pot and crafting_special_* recipe of the data pack.\n")
	f.WriteString("var SpecialRecipes = []SpecialRecipe{\n")
	for _, s := range specials {
		f.Printf("\t{%s},\n", s)
	}
	f.WriteString("}\n\n")
}

func (r ingredientResolver) special(file, id, kind string, recipe obj) (string, bool, error) {
	if kind == "minecraft:crafting_special_repairitem" {
		return fmt.Sprintf("ID: %q, Kind: SpecialRepair", id), true, nil
	}
	var specialKind string
	switch kind {
	case "minecraft:crafting_decorated_pot":
		specialKind = "SpecialPot"
	case "minecraft:crafting_special_bookcloning":
		specialKind = "SpecialBook"
	case "minecraft:crafting_special_mapextending":
		specialKind = "SpecialMap"
	case "minecraft:crafting_special_firework_rocket":
		specialKind = "SpecialRocket"
	case "minecraft:crafting_special_firework_star":
		specialKind = "SpecialStar"
	case "minecraft:crafting_special_firework_star_fade":
		specialKind = "SpecialFade"
	case "minecraft:crafting_special_bannerduplicate":
		specialKind = "SpecialBanner"
	case "minecraft:crafting_special_shielddecoration":
		specialKind = "SpecialShield"
	default:
		return "", false, nil
	}
	result := asObj(recipe.field("result"), "a result")
	if result.has("components") {
		return "", true, fmt.Errorf("%s: a %s result with components is not modelled", file, kind)
	}
	resultID := 0
	if result.has("id") {
		resultID = r.itemID(result.str("id"))
	}
	count := result.intOr("count", 1)
	parts := []string{fmt.Sprintf("ID: %q", id), "Kind: " + specialKind}
	addIng := func(goName, jsonName string) {
		parts = append(parts, fmt.Sprintf("%s: Ingredient%s", goName, goInts(r.ingredient(recipe.field(jsonName)))))
	}
	switch kind {
	case "minecraft:crafting_decorated_pot":
		addIng("Back", "back")
		addIng("Left", "left")
		addIng("Right", "right")
		addIng("Front", "front")
	case "minecraft:crafting_special_bookcloning":
		addIng("Source", "source")
		addIng("Material", "material")
		lo, hi := 0, 1
		if recipe.has("allowed_generations") {
			value := recipe.field("allowed_generations")
			if n, ok := asNum(value); ok {
				lo, hi = int(n), int(n)
			} else {
				bounds := asObj(value, "allowed_generations")
				lo, hi = bounds.intOr("min", 0), bounds.intOr("max", 2)
			}
		}
		parts = append(parts, fmt.Sprintf("GenMin: %d, GenMax: %d", lo, hi))
	case "minecraft:crafting_special_mapextending":
		addIng("Map", "map")
		addIng("Material", "material")
	case "minecraft:crafting_special_firework_rocket":
		addIng("Shell", "shell")
		addIng("Fuel", "fuel")
		addIng("Star", "star")
	case "minecraft:crafting_special_firework_star":
		addIng("Fuel", "fuel")
		addIng("Trail", "trail")
		addIng("Twinkle", "twinkle")
		addIng("Dye", "dye")
		shapesObj := asObj(recipe.field("shapes"), "shapes")
		shapeNames := [5]string{"small_ball", "large_ball", "star", "creeper", "burst"}
		var shapes [5]string
		for i, name := range shapeNames {
			if shapesObj.has(name) {
				shapes[i] = goInts(r.ingredient(shapesObj[name]))
			} else {
				shapes[i] = "nil"
			}
		}
		parts = append(parts, "Shapes: [5]Ingredient{"+strings.Join(shapes[:], ", ")+"}")
	case "minecraft:crafting_special_firework_star_fade":
		addIng("Dye", "dye")
		addIng("Target", "target")
	case "minecraft:crafting_special_bannerduplicate":
		addIng("Banner", "banner")
	case "minecraft:crafting_special_shielddecoration":
		addIng("Target", "target")
		addIng("Banner", "banner")
	}
	parts = append(parts, fmt.Sprintf("ResultID: %d, ResultCount: %d", resultID, count))
	return strings.Join(parts, ", "), true, nil
}

func (r ingredientResolver) rewriting(file, id, kind string, recipe, result obj) (transmute, dye, error) {
	if result.has("components") {
		return transmute{}, dye{}, fmt.Errorf("%s: a %s result with components is not modelled", file, kind)
	}
	resultID := 0
	if result.has("id") {
		resultID = r.itemID(result.str("id"))
	}
	count := result.intOr("count", 1)
	if kind == "minecraft:crafting_dye" {
		return transmute{}, dye{id, r.ingredient(recipe.field("target")), r.ingredient(recipe.field("dye")), resultID, count}, nil
	}
	lo, hi := materialBounds(recipe)
	return transmute{id, r.ingredient(recipe.field("input")), r.ingredient(recipe.field("material")),
		lo, hi, resultID, count, recipe.boolOr("add_material_count_to_result", false)}, dye{}, nil
}

func runRecipes(e *env) error {
	registries, err := e.ref.Registries()
	if err != nil {
		return err
	}
	itemEntries := registries["minecraft:item"].Entries
	items := make(map[string]int, itemEntries.Len())
	for name, entry := range itemEntries.All() {
		items[name] = entry.ProtocolID
	}
	trimPatterns, err := indexedRegistry(e, "minecraft:trim_pattern")
	if err != nil {
		return err
	}
	trimMaterials, err := indexedRegistry(e, "minecraft:trim_material")
	if err != nil {
		return err
	}
	dp, err := e.ref.DataPack()
	if err != nil {
		return err
	}
	defer dp.Close()
	r := ingredientResolver{itemTags{items, dp}}
	potions := map[string]int{}
	for name, entry := range registries["minecraft:potion"].Entries.All() {
		potions[name] = entry.ProtocolID
	}
	componentsDir := e.ref.ReportPath("minecraft/components/item")

	trimMaterialOf := func(item string) int {
		file := path.Join(componentsDir, item[strings.LastIndex(item, ":")+1:]+".json")
		components, _ := readObj(file).obj("components")
		provides, present := components["minecraft:provides_trim_material"]
		if !present {
			fail("%s provides no trim material, want one for the smithing table", item)
		}
		name, _ := provides.(string)
		id, ok := trimMaterials[name]
		if !ok {
			fail("no trim material %v in the registry", provides)
		}
		return id
	}

	trimMaterialItems := map[int]int{}
	tagFile := "minecraft/tags/item/trim_materials.json"
	tagBytes, err := dpRead(dp, tagFile)
	if err != nil {
		return err
	}
	for _, v := range decode(tagBytes, tagFile).list("values") {
		value := asStr(v, "a tag value")
		if strings.HasPrefix(value, "#") {
			return fmt.Errorf("the trim_materials tag names the nested tag %s, which this generator does not read", value)
		}
		trimMaterialItems[r.itemID(value)] = trimMaterialOf(value)
	}

	type shaped struct {
		id            string
		width, height int
		cells         [][]int
		result, count int
	}
	type shapeless struct {
		id            string
		ingredients   [][]int
		result, count int
	}
	type stewRecipe struct {
		id            string
		ingredients   [][]int
		result, count int
		effect        string
		duration      int
	}
	type cooking struct {
		id            string
		ingredient    []int
		result, count int
		experience    float64
		cookTime      int
	}
	type smithingTransform struct {
		id string
		smithingIngredients
		result, count int
	}
	type smithingTrim struct {
		id string
		smithingIngredients
		pattern int
	}
	var (
		shapedRecipes    []shaped
		shapelessRecipes []shapeless
		stew             []stewRecipe
		imbues           []imbue
		transmutes       []transmute
		dyes             []dye
		specials         []string
		transforms       []smithingTransform
		trims            []smithingTrim
		brews            []brewing
		skipped          = map[string]int{}
	)
	cookingKinds := []string{"minecraft:smelting", "minecraft:blasting", "minecraft:smoking", "minecraft:campfire_cooking"}
	cookingRecipes := map[string][]cooking{}

	files, err := vanilla.Files(dp, "minecraft/recipe", ".json")
	if err != nil {
		return err
	}
	for _, rel := range files {
		file := path.Join("minecraft/recipe", rel)
		id := "minecraft:" + strings.TrimSuffix(rel, ".json")
		b, err := dpRead(dp, file)
		if err != nil {
			return err
		}
		recipe := decode(b, file)
		kind := recipe.str("type")
		if !slices.Contains(keptRecipes, kind) {
			skipped[kind]++
			continue
		}
		smithing := func() smithingIngredients {
			s := smithingIngredients{
				template: r.optional(recipe, "template"), hasTemplate: recipe.has("template"),
				base:     r.ingredient(recipe.field("base")),
				addition: r.optional(recipe, "addition"), hasAddition: recipe.has("addition"),
			}
			return s
		}
		if kind == "minecraft:smithing_trim" {
			pattern := recipe.str("pattern")
			patternID, ok := trimPatterns[pattern]
			if !ok {
				return fmt.Errorf("no trim pattern %s in the registry", pattern)
			}
			trims = append(trims, smithingTrim{id, smithing(), patternID})
			continue
		}
		if kind == "minecraft:smithing_transform" {
			result := asObj(recipe.field("result"), "a result")
			if result.has("components") {
				skipped[kind+" with components"]++
				continue
			}
			transforms = append(transforms, smithingTransform{id, smithing(), r.itemID(result.str("id")), result.intOr("count", 1)})
			continue
		}
		if kind == "minecraft:brewing" {
			brews = append(brews, r.brewing(file, id, recipe, potions))
			continue
		}
		if s, isSpecial, err := r.special(file, id, kind, recipe); err != nil {
			return err
		} else if isSpecial {
			specials = append(specials, s)
			continue
		}
		result := asObj(recipe.field("result"), "a result")
		if kind == "minecraft:crafting_imbue" {
			imbues = append(imbues, imbue{id, r.ingredient(recipe.field("source")), r.ingredient(recipe.field("material")),
				r.itemID(result.str("id")), result.intOr("count", 1)})
			continue
		}
		if kind == "minecraft:crafting_transmute" || kind == "minecraft:crafting_dye" {
			t, d, err := r.rewriting(file, id, kind, recipe, result)
			if err != nil {
				return err
			}
			if kind == "minecraft:crafting_dye" {
				dyes = append(dyes, d)
			} else {
				transmutes = append(transmutes, t)
			}
			continue
		}
		if kind == "minecraft:crafting_shapeless" && result.has("components") {
			effect, err := readStewEffect(file, result)
			if err != nil {
				return err
			}
			if effect != nil {
				var ingredients [][]int
				for _, v := range recipe.list("ingredients") {
					ingredients = append(ingredients, r.ingredient(v))
				}
				stew = append(stew, stewRecipe{id, ingredients, r.itemID(result.str("id")), result.intOr("count", 1), effect.id, effect.duration})
				continue
			}
		}

		if result.has("components") {
			skipped[kind+" with components"]++
			continue
		}
		resultID, resultCount := r.itemID(result.str("id")), result.intOr("count", 1)
		switch kind {
		case "minecraft:crafting_shaped":
			rows := shrunkPattern(recipe)
			key := map[rune][]int{}
			keyObj, _ := recipe.obj("key")
			for char, value := range keyObj {
				key[[]rune(char)[0]] = r.ingredient(value)
			}
			var cells [][]int
			for _, row := range rows {
				for _, char := range row {
					cells = append(cells, key[char])
				}
			}
			shapedRecipes = append(shapedRecipes, shaped{id, len(rows[0]), len(rows), cells, resultID, resultCount})
		case "minecraft:crafting_shapeless":
			var ingredients [][]int
			for _, v := range recipe.list("ingredients") {
				ingredients = append(ingredients, r.ingredient(v))
			}
			shapelessRecipes = append(shapelessRecipes, shapeless{id, ingredients, resultID, resultCount})
		default:
			cookingRecipes[kind] = append(cookingRecipes[kind], cooking{
				id, r.ingredient(recipe.field("ingredient")),
				resultID, resultCount, recipe.numOr("experience", 0), recipe.intOr("cookingtime", defaultCookTime[kind])})
		}
	}

	f := e.file("registry", "from the vanilla {version} data pack's recipes")
	f.WriteString(recipeTypes)
	f.WriteString("// ShapedRecipes holds every crafting_shaped recipe of the data pack.\n")
	f.WriteString("var ShapedRecipes = []ShapedRecipe{\n")
	for _, s := range shapedRecipes {
		f.Printf("\t{%q, %d, %d, []Ingredient{%s}, %d, %d},\n", s.id, s.width, s.height, ingredientLists(s.cells), s.result, s.count)
	}
	f.WriteString("}\n\n")
	f.WriteString("// ShapelessRecipes holds every crafting_shapeless recipe of the data pack.\n")
	f.WriteString("var ShapelessRecipes = []ShapelessRecipe{\n")
	for _, s := range shapelessRecipes {
		f.Printf("\t{%q, []Ingredient{%s}, %d, %d},\n", s.id, ingredientLists(s.ingredients), s.result, s.count)
	}
	f.WriteString("}\n\n")
	f.WriteString("// StewRecipes holds every suspicious stew recipe of the data pack.\n")
	f.WriteString("var StewRecipes = []StewRecipe{\n")
	for _, s := range stew {
		f.Printf("\t{%q, []Ingredient{%s}, %d, %d, \"%s\", %d},\n", s.id, ingredientLists(s.ingredients), s.result, s.count, s.effect, s.duration)
	}
	f.WriteString("}\n\n")
	writeRewriting(f, imbues, transmutes, dyes, specials)
	for i, kind := range cookingKinds {
		variable := []string{"SmeltingRecipes", "BlastingRecipes", "SmokingRecipes", "CampfireCookingRecipes"}[i]
		f.Printf("// %s holds every %s recipe of the data pack.\n", variable, kind)
		f.Printf("var %s = []CookingRecipe{\n", variable)
		for _, c := range cookingRecipes[kind] {
			f.Printf("\t{\"%s\", Ingredient%s, %d, %d, %s, %d},\n", c.id, goInts(c.ingredient), c.result, c.count,
				gogen.Float(c.experience), c.cookTime)
		}
		f.WriteString("}\n\n")
	}
	f.WriteString("// SmithingTransformRecipes holds every smithing_transform recipe of the data pack.\n")
	f.WriteString("var SmithingTransformRecipes = []SmithingTransformRecipe{\n")
	for _, s := range transforms {
		f.Printf("\t{%q, %s, %s, %s, %d, %d},\n", s.id, goField(s.template, s.hasTemplate), goField(s.base, true),
			goField(s.addition, s.hasAddition), s.result, s.count)
	}
	f.WriteString("}\n\n")
	f.WriteString("// SmithingTrimRecipes holds every smithing_trim recipe of the data pack.\n")
	f.WriteString("var SmithingTrimRecipes = []SmithingTrimRecipe{\n")
	for _, s := range trims {
		f.Printf("\t{%q, %s, %s, %s, %d},\n", s.id, goField(s.template, s.hasTemplate), goField(s.base, true),
			goField(s.addition, s.hasAddition), s.pattern)
	}
	f.WriteString("}\n\n")
	f.WriteString("// BrewingRecipes holds every brewing recipe of the data pack.\n")
	f.WriteString("var BrewingRecipes = []BrewingRecipe{\n")
	for _, b := range brews {
		f.Printf("\t{%q, Ingredient%s, %d, Ingredient%s, %d, 1, %d, nil, nil},\n", b.id, goInts(b.input), b.potion, goInts(b.reagent), b.result, b.resultPotion)
	}
	f.WriteString("}\n\n")
	writeTrimMaterials(f, trimMaterialItems)

	for _, name := range sortedKeys(skipped) {
		e.logf("recipes: skipped %d of %s", skipped[name], name)
	}
	e.logf("recipes: %d shaped, %d shapeless, %d smelting, %d blasting, %d smoking, %d smithing_transform, %d smithing_trim, %d brewing, %d trim materials",
		len(shapedRecipes), len(shapelessRecipes), len(cookingRecipes["minecraft:smelting"]), len(cookingRecipes["minecraft:blasting"]),
		len(cookingRecipes["minecraft:smoking"]), len(transforms), len(trims), len(brews), len(trimMaterialItems))
	return e.emit("registry/recipes_gen.go", f)
}

func writeTrimMaterials(f *gogen.File, trimMaterialItems map[int]int) {
	f.WriteString(`// TrimMaterials maps each item that names a trim material in its
// minecraft:provides_trim_material component to that material's ID in the
// minecraft:trim_material registry: the addition of a smithing_trim takes
// the material of its trim from the item it was given.
`)
	f.WriteString("var TrimMaterials = map[int32]int32{\n")
	ids := make([]int, 0, len(trimMaterialItems))
	for id := range trimMaterialItems {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		f.Printf("\t%d: %d,\n", id, trimMaterialItems[id])
	}
	f.WriteString("}\n\n")
}

func indexedRegistry(e *env, registry string) (map[string]int, error) {
	names, err := syncedEntries(e, registry)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(names))
	for id, name := range names {
		out[name] = id
	}
	return out, nil
}

func shrunkPattern(recipe obj) []string {
	var rows []string
	for _, row := range recipe.list("pattern") {
		rows = append(rows, asStr(row, "a pattern row"))
	}
	top, bottom, left, right := len(rows), -1, math.MaxInt, -1
	for y, row := range rows {
		if strings.Trim(row, " ") == "" {
			continue
		}
		top, bottom = min(top, y), max(bottom, y)
		left = min(left, len(row)-len(strings.TrimLeft(row, " ")))
		right = max(right, len(strings.TrimRight(row, " "))-1)
	}
	if bottom < 0 {
		fail("a shaped recipe's pattern has no symbol")
	}
	rows = rows[top : bottom+1]
	for i, row := range rows {
		rows[i] = row[left : right+1]
	}
	return rows
}
