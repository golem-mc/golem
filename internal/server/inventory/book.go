package inventory

import (
	"maps"
	"slices"

	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type RecipeBook struct {
	Settings      RecipeBookSettings
	Known         []string
	ToBeDisplayed []string
}

type RecipeBookSettings struct {
	Open      [4]bool
	Filtering [4]bool
}

var recipeBookSettingKeys = [4][2]string{
	{"isGuiOpen", "isFilteringCraftable"},
	{"isFurnaceGuiOpen", "isFurnaceFilteringCraftable"},
	{"isBlastingFurnaceGuiOpen", "isBlastingFurnaceFilteringCraftable"},
	{"isSmokerGuiOpen", "isSmokerFilteringCraftable"},
}

func FreshRecipeBook() *RecipeBook {
	book := &RecipeBook{}
	displays := registry.CraftingDisplaysNow()
	for i := range displays {
		if displays[i].Fresh {
			book.Known = append(book.Known, displays[i].Name)
			book.ToBeDisplayed = append(book.ToBeDisplayed, displays[i].Name)
		}
	}
	return book
}

func RecipeBookOf(root nbt.Compound) *RecipeBook {
	book, ok := nbt.Get[nbt.Compound](root, "recipeBook")
	if !ok {
		return FreshRecipeBook()
	}
	version := advancement.DefaultDataVersion
	if v, ok := nbt.Get[nbt.Int](root, "DataVersion"); ok {
		version = int(v)
	}
	readNames := func(field string) []string {
		list, ok := nbt.Get[nbt.List](book, field)
		if !ok || list.Elem != nbt.TypeString {
			return nil
		}
		var names []string
		for _, item := range list.Items {
			if name, ok := item.(nbt.String); ok {
				names = append(names, advancement.RenameRecipe(string(name), version))
			}
		}
		return names
	}
	read := &RecipeBook{Known: readNames("recipes"), ToBeDisplayed: readNames("toBeDisplayed")}
	for i := range read.Settings.Open {
		if open, ok := nbt.Get[nbt.Byte](book, recipeBookSettingKeys[i][0]); ok {
			read.Settings.Open[i] = open != 0
		}
		if filtering, ok := nbt.Get[nbt.Byte](book, recipeBookSettingKeys[i][1]); ok {
			read.Settings.Filtering[i] = filtering != 0
		}
	}
	return read
}

func (b *RecipeBook) Clone() *RecipeBook {
	return &RecipeBook{
		Settings:      b.Settings,
		Known:         slices.Clone(b.Known),
		ToBeDisplayed: slices.Clone(b.ToBeDisplayed),
	}
}

func (b *RecipeBook) Knows(name string) bool {
	return slices.Contains(b.Known, name)
}

func (b *RecipeBook) MarkSeen(name string) {
	b.ToBeDisplayed = slices.DeleteFunc(b.ToBeDisplayed, func(n string) bool {
		return n == name
	})
}

func (b *RecipeBook) Award(names []string) (*RecipeBook, []string) {
	next := b.Clone()
	held := make(map[string]struct{}, len(next.Known)+len(names))
	for _, name := range next.Known {
		held[name] = struct{}{}
	}
	var added []string
	for _, name := range names {
		if _, ok := held[name]; ok {
			continue
		}
		held[name] = struct{}{}
		next.Known = append(next.Known, name)
		next.ToBeDisplayed = append(next.ToBeDisplayed, name)
		added = append(added, name)
	}
	if len(added) == 0 {
		return nil, nil
	}
	return next, added
}

func (b *RecipeBook) Revoke(names []string) (*RecipeBook, []string) {
	held := make(map[string]struct{}, len(b.Known))
	for _, name := range b.Known {
		held[name] = struct{}{}
	}
	drop := make(map[string]struct{}, len(names))
	var removed []string
	for _, name := range names {
		if _, ok := held[name]; !ok {
			continue
		}
		if _, dup := drop[name]; dup {
			continue
		}
		drop[name] = struct{}{}
		removed = append(removed, name)
	}
	if len(removed) == 0 {
		return nil, nil
	}
	next := b.Clone()
	gone := func(n string) bool { _, ok := drop[n]; return ok }
	next.Known = slices.DeleteFunc(next.Known, gone)
	next.ToBeDisplayed = slices.DeleteFunc(next.ToBeDisplayed, gone)
	return next, removed
}

func (b *RecipeBook) Tag(root nbt.Compound) nbt.Compound {
	return b.OrderedTag(root).Entries()
}

func (b *RecipeBook) OrderedTag(root nbt.Compound) *nbt.OrderedCompound {
	compound, ok := nbt.Get[nbt.Compound](root, "recipeBook")
	if !ok {
		compound = nbt.Compound{}
	} else {
		compound = maps.Clone(compound)
	}
	out := nbt.NewOrderedCompound(10)
	names := func(list []string) nbt.List {
		items := make([]nbt.Tag, 0, len(list))
		for _, name := range list {
			items = append(items, nbt.String(name))
		}
		return nbt.List{Elem: nbt.TypeString, Items: items}
	}
	for i := range b.Settings.Open {
		if b.Settings.Open[i] {
			out.Set(recipeBookSettingKeys[i][0], nbt.Byte(1))
		}
		delete(compound, recipeBookSettingKeys[i][0])
		if b.Settings.Filtering[i] {
			out.Set(recipeBookSettingKeys[i][1], nbt.Byte(1))
		}
		delete(compound, recipeBookSettingKeys[i][1])
	}
	out.Set("recipes", names(b.Known))
	out.Set("toBeDisplayed", names(b.ToBeDisplayed))
	delete(compound, "recipes")
	delete(compound, "toBeDisplayed")
	for _, key := range nbt.HashOrderedKeys(compound) {
		out.Set(key, compound[key])
	}
	return out
}
