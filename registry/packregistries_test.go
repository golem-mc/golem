package registry

import (
	"testing"

	"github.com/golem-mc/golem/nbt"
)

func TestApplyPackRegistriesPreservesBuiltinIDs(t *testing.T) {
	// Startup publishes process-wide registry entries.
	t.Cleanup(func() { ApplyPackRegistries(nil) })
	data := nbt.Compound{"x": nbt.Int(1)}
	overworldID := MustID("minecraft:dimension_type", "minecraft:overworld")
	problems := ApplyPackRegistries(map[string]map[string]nbt.Tag{
		"minecraft:worldgen/biome": {"pk:new": data, "minecraft:plains": data},
		"minecraft:dimension_type": {"pk:new": data, "minecraft:overworld": data},
	})
	if len(problems) != 1 {
		t.Errorf("problems = %q, want the new biome skipped", problems)
	}
	biomes, _ := Get("minecraft:worldgen/biome")
	if biomes.ID("pk:new") >= 0 || biomes.Data["minecraft:plains"] == nil || len(biomes.Data) != 1 {
		t.Errorf("biomes: pk:new at %d, data %v; want no pk:new and plains' data", biomes.ID("pk:new"), biomes.Data)
	}
	dims, _ := Get("minecraft:dimension_type")
	if got := dims.ID("minecraft:overworld"); got != overworldID || dims.Data["minecraft:overworld"] == nil {
		t.Errorf("overridden overworld: ID %d, data %v, want ID %d with data", got, dims.Data["minecraft:overworld"], overworldID)
	}
	if dims.ID("pk:new") != int32(len(dims.Entries)-1) || dims.Data["pk:new"] == nil {
		t.Errorf("pk:new: ID %d, data %v, want an appended entry with data", dims.ID("pk:new"), dims.Data["pk:new"])
	}
}
