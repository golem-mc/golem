package world

import (
	"testing"

	"github.com/golem-mc/golem/nbt"
)

// A chunk file's brushable block reads its hit direction through the byte
// codec and keeps no item beside a loot table.
// vanilla: BrushableBlockEntity.loadAdditional, Direction.LEGACY_ID_CODEC
func TestFilterSavedCarriedReadsBrushable(t *testing.T) {
	t.Parallel()
	diamond := nbt.Compound{"id": nbt.String("minecraft:diamond"), "count": nbt.Int(1)}
	entry := nbt.Compound{
		"id": nbt.String("minecraft:brushable_block"), "hit_direction": nbt.Long(4294967298), "item": diamond,
	}
	filterSavedCarried(entry)
	if got, ok := nbt.Get[nbt.Byte](entry, "hit_direction"); !ok || got != 2 {
		t.Errorf("hit_direction = %#v, want 2b", entry["hit_direction"])
	}
	if _, ok := entry["item"]; !ok {
		t.Errorf("item dropped without a loot table: %v", entry)
	}
	entry["LootTable"] = nbt.String("archaeology/desert_pyramid")
	filterSavedCarried(entry)
	if _, ok := entry["item"]; ok {
		t.Errorf("item kept beside a loot table: %v", entry)
	}
}
