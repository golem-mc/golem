package rules

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func anvilItem(t *testing.T, name string) int32 {
	t.Helper()
	id, ok := registry.ItemID(name)
	if !ok {
		t.Fatalf("the item registry has no %s", name)
	}
	return id
}

func aSword(t *testing.T, damage, count, repairCost int32) protocol.ItemStack {
	t.Helper()
	s := protocol.ItemStack{ItemID: anvilItem(t, "minecraft:diamond_sword"), Count: count, Damage: damage}
	s.RepairCost = repairCost
	return s
}

func aBook(t *testing.T, ench map[int32]int32) protocol.ItemStack {
	t.Helper()
	s := protocol.ItemStack{ItemID: anvilItem(t, "minecraft:enchanted_book"), Count: 1}
	s.StoredEnchantments = ench
	return s
}

const sharpness, smite, efficiency = int32(33), int32(35), int32(8)

func TestAnvilCombineMaterialRepair(t *testing.T) {
	diamond := protocol.ItemStack{ItemID: anvilItem(t, "minecraft:diamond"), Count: 1}
	a := AnvilCombine(aSword(t, 780, 1, 0), diamond, "", false)
	if a.Cost != 1 || a.Consumed != 1 || a.OnlyRenaming {
		t.Fatalf("one mending: cost %d consumed %d renaming %v", a.Cost, a.Consumed, a.OnlyRenaming)
	}
	if a.Result.Damage != 390 || a.Result.RepairCost != 1 || len(a.Result.Enchantments) != 0 {
		t.Fatalf("one mending result: %+v", a.Result)
	}

	diamond.Count = 2
	a = AnvilCombine(aSword(t, 780, 1, 0), diamond, "", false)
	if a.Cost != 2 || a.Consumed != 2 || a.Result.Damage != 0 {
		t.Fatalf("two mendings: %+v", a)
	}
	a = AnvilCombine(aSword(t, 0, 1, 0), diamond, "", false)
	if !a.Result.Empty() || a.Cost != 0 {
		t.Fatalf("pristine repair: %+v", a)
	}
}

func TestAnvilCombineSameItem(t *testing.T) {
	a := AnvilCombine(aSword(t, 400, 1, 0), aSword(t, 200, 1, 0), "", false)

	if a.Cost != 2 || a.Result.Damage != 0 || a.Result.RepairCost != 1 {
		t.Fatalf("same item: %+v", a)
	}

	if a := AnvilCombine(aSword(t, 0, 1, 0), aSword(t, 0, 1, 0), "", false); !a.Result.Empty() || a.Cost != 0 {
		t.Fatalf("pristine pair: %+v", a)
	}

	stick := protocol.ItemStack{ItemID: anvilItem(t, "minecraft:stick"), Count: 1}
	if a := AnvilCombine(aSword(t, 400, 1, 0), stick, "", false); !a.Result.Empty() || a.Cost != 0 {
		t.Fatalf("stick: %+v", a)
	}
}

func TestAnvilCombineRename(t *testing.T) {
	nothing := protocol.ItemStack{}
	a := AnvilCombine(aSword(t, 0, 1, 0), nothing, "Excalibur", false)
	if a.Cost != 1 || !a.OnlyRenaming || a.Consumed != 0 {
		t.Fatalf("rename: %+v", a)
	}
	if a.Result.CustomName == nil || a.Result.CustomName.Text != "Excalibur" || a.Result.RepairCost != 0 {
		t.Fatalf("rename result: %+v", a.Result)
	}

	diamond := protocol.ItemStack{ItemID: anvilItem(t, "minecraft:diamond"), Count: 1}
	a = AnvilCombine(aSword(t, 780, 1, 0), diamond, "Excalibur", false)
	if a.Cost != 2 || a.Result.Damage != 390 || a.Result.RepairCost != 1 || a.Result.CustomName == nil {
		t.Fatalf("rename beside a mending: %+v", a)
	}

	named := aSword(t, 0, 1, 0)
	text := protocol.Text{Text: "Excalibur"}
	named.CustomName = &text
	a = AnvilCombine(named, aSword(t, 0, 1, 0), " ", false)
	if a.Cost != 1 || !a.OnlyRenaming || a.Result.CustomName != nil {
		t.Fatalf("blank rename: %+v", a)
	}
	if left := AnvilTake(aSword(t, 0, 1, 0), a); left.ItemID != named.ItemID {
		t.Fatalf("rename take keeps the extra: %+v", left)
	}

	a = AnvilCombine(named, nothing, "Excalibur", false)
	if !a.Result.Empty() || a.Cost != 0 {
		t.Fatalf("same name: %+v", a)
	}

	a = AnvilCombine(aSword(t, 0, 1, 0), nothing, "Diamond Sword", false)
	if !a.Result.Empty() || a.Cost != 0 {
		t.Fatalf("default name: %+v", a)
	}
}

func TestAnvilCombineTooExpensive(t *testing.T) {
	book := aBook(t, map[int32]int32{sharpness: 1})
	a := AnvilCombine(aSword(t, 0, 1, 39), book, "", false)
	if !a.Result.Empty() || a.Cost != 40 {
		t.Fatalf("too expensive: %+v", a)
	}

	a = AnvilCombine(aSword(t, 0, 1, 39), book, "", true)
	if a.Result.Empty() || a.Cost != 40 || a.Result.RepairCost != 79 {
		t.Fatalf("creative too expensive: %+v", a)
	}

	a = AnvilCombine(aSword(t, 0, 1, 39), protocol.ItemStack{}, "X", false)
	if a.Result.Empty() || a.Cost != 39 || a.Result.RepairCost != 39 {
		t.Fatalf("rename cap: %+v", a)
	}

	if a := AnvilCombine(aSword(t, 0, 1, 39), protocol.ItemStack{}, "", false); !a.Result.Empty() || a.Cost != 0 {
		t.Fatalf("no work: %+v", a)
	}
}

func TestAnvilCombineEnchantBook(t *testing.T) {

	a := AnvilCombine(aBook(t, map[int32]int32{sharpness: 1}), aBook(t, map[int32]int32{sharpness: 1}), "", false)
	if a.Cost != 2 || a.Consumed != 0 || a.OnlyRenaming {
		t.Fatalf("book level up: %+v", a)
	}
	if lvl := a.Result.StoredEnchantments[sharpness]; lvl != 2 || len(a.Result.StoredEnchantments) != 1 {
		t.Fatalf("book level up result: %+v", a.Result.StoredEnchantments)
	}

	enchanted := aSword(t, 0, 1, 0)
	enchanted.Enchantments = map[int32]int32{sharpness: 1}
	a = AnvilCombine(enchanted, aBook(t, map[int32]int32{sharpness: 1}), "", false)
	if a.Cost != 2 || len(a.Result.StoredEnchantments) != 0 || a.Result.Enchantments[sharpness] != 2 {
		t.Fatalf("book onto sword: %+v", a)
	}

	a = AnvilCombine(aBook(t, map[int32]int32{sharpness: 1}), enchanted, "", false)
	if !a.Result.Empty() || a.Cost != 0 {
		t.Fatalf("sword onto book: %+v", a)
	}

	a = AnvilCombine(aBook(t, map[int32]int32{sharpness: 1}), aBook(t, map[int32]int32{sharpness: 2}), "", false)
	if a.Cost != 2 || a.Result.StoredEnchantments[sharpness] != 2 {
		t.Fatalf("book onto book: %+v", a)
	}
}

func TestAnvilCombineIncompatible(t *testing.T) {

	a := AnvilCombine(enchantedSword(t, 3), aBook(t, map[int32]int32{smite: 2}), "", false)
	if !a.Result.Empty() || a.Cost != 0 {
		t.Fatalf("smite against sharpness: %+v", a)
	}

	a = AnvilCombine(enchantedSword(t, 1), aBook(t, map[int32]int32{efficiency: 1, sharpness: 2}), "", false)
	if a.Result.Empty() || a.Cost != 2 || a.Result.Enchantments[sharpness] != 2 {
		t.Fatalf("efficiency refused: %+v", a)
	}
	if len(a.Result.Enchantments) != 1 {
		t.Fatalf("efficiency refused result: %+v", a.Result.Enchantments)
	}

	a = AnvilCombine(enchantedSword(t, 1), aBook(t, map[int32]int32{efficiency: 1}), "", true)
	if a.Result.Empty() || a.Cost != 1 || a.Result.Enchantments[efficiency] != 1 {
		t.Fatalf("creative anything: %+v", a)
	}
}

func enchantedSword(t *testing.T, level int32) protocol.ItemStack {
	t.Helper()
	s := aSword(t, 0, 1, 0)
	s.Enchantments = map[int32]int32{sharpness: level}
	return s
}

func TestAnvilTake(t *testing.T) {
	diamond := protocol.ItemStack{ItemID: anvilItem(t, "minecraft:diamond"), Count: 2}

	if left := AnvilTake(diamond, AnvilAnswer{Consumed: 1}); left.Count != 1 {
		t.Fatalf("mending take: %+v", left)
	}

	if left := AnvilTake(diamond, AnvilAnswer{Consumed: 2}); !left.Empty() {
		t.Fatalf("mending take all: %+v", left)
	}

	if left := AnvilTake(diamond, AnvilAnswer{OnlyRenaming: true}); left.Count != 2 {
		t.Fatalf("rename take: %+v", left)
	}
	if left := AnvilTake(diamond, AnvilAnswer{}); !left.Empty() {
		t.Fatalf("combine take: %+v", left)
	}
}

func TestAnvilRefusesRemovedEnchantments(t *testing.T) {
	sword := aSword(t, 0, 1, 0)
	sword.Remove(protocol.DataComponentEnchantments)

	book := aBook(t, map[int32]int32{sharpness: 1})
	combine := AnvilCombine(sword, book, "", false)
	if !combine.Result.Empty() || combine.Cost != 0 {
		t.Errorf("combine: %+v, want empty result and zero cost", combine)
	}

	rename := AnvilCombine(sword, protocol.ItemStack{}, "Renamed", false)
	if !rename.Result.Empty() || rename.Cost != 0 {
		t.Errorf("rename: %+v, want empty result and zero cost", rename)
	}

	strippedBook := aBook(t, nil)
	strippedBook.Remove(protocol.DataComponentStoredEnchantments)
	bookCombine := AnvilCombine(strippedBook, book, "", false)
	if !bookCombine.Result.Empty() || bookCombine.Cost != 0 {
		t.Errorf("stripped book combine: %+v, want empty result and zero cost", bookCombine)
	}
	bookRename := AnvilCombine(strippedBook, protocol.ItemStack{}, "Renamed", false)
	if !bookRename.Result.Empty() || bookRename.Cost != 0 {
		t.Errorf("stripped book rename: %+v, want empty result and zero cost", bookRename)
	}
}

func TestAnvilRestoresRemovedRepairCost(t *testing.T) {
	sword := aSword(t, 0, 1, 25)
	sword.Remove(protocol.DataComponentRepairCost)

	book := aBook(t, map[int32]int32{sharpness: 1})
	answer := AnvilCombine(sword, book, "", false)
	if answer.Result.Empty() || answer.Cost != 1 || answer.Result.RepairCost != 1 || answer.Result.Enchantments[sharpness] != 1 ||
		len(answer.Result.Enchantments) != 1 || len(answer.Result.RemovedNames()) != 0 {
		t.Fatalf("combine = cost %d, repair cost %d, enchantments %v, removals %v, want 1, 1, Sharpness I, no removals",
			answer.Cost, answer.Result.RepairCost, answer.Result.Enchantments, answer.Result.RemovedNames())
	}

	rename := AnvilCombine(sword, protocol.ItemStack{}, "Renamed", false)
	if rename.Result.Empty() || rename.Cost != 1 || !rename.OnlyRenaming ||
		rename.Result.CustomName == nil || rename.Result.CustomName.Text != "Renamed" ||
		rename.Result.RepairCost != 0 || len(rename.Result.RemovedNames()) != 0 {
		t.Errorf("rename: %+v, want renamed sword with cost 1, repair cost 0 and no removals", rename)
	}
}
