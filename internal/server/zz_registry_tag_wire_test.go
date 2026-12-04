package server

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/golem-mc/golem/registry"
)

func TestRegistryTagWireGolden(t *testing.T) {
	old := registry.CurrentTagLookup()
	t.Cleanup(old.Publish)
	for _, test := range []struct {
		name string
		pack registry.PackTags
		want string
	}{
		{name: "builtin", want: "af504dfee14063cd1be62c0e7607d8cbda7cf21a2d0c372a714d800ef8745697"},
		{name: "pack", want: "68b0926b4b6332908b1c8b5ad1d0e0b1fb3b3d6cd1d48710506b91a680c6e32d", pack: registry.PackTags{
			"minecraft:block":          {"test:stones": {Entries: []registry.PackTagEntry{{ID: "minecraft:stone", Required: true}, {ID: "minecraft:dirt", Tag: true, Required: true}}}},
			"minecraft:item":           {"minecraft:arrows": {Replace: true}, "test:ores": {Entries: []registry.PackTagEntry{{ID: "minecraft:iron_ore", Required: true}}}},
			"minecraft:entity_type":    {"test:animals": {Entries: []registry.PackTagEntry{{ID: "minecraft:sheep", Required: true}}}},
			"minecraft:worldgen/biome": {"test:biomes": {Entries: []registry.PackTagEntry{{ID: "minecraft:plains", Required: true}}}},
			"minecraft:damage_type":    {"test:damage": {Entries: []registry.PackTagEntry{{ID: "minecraft:fall", Required: true}}}},
			"minecraft:enchantment":    {"test:enchantments": {Entries: []registry.PackTagEntry{{ID: "minecraft:sharpness", Required: true}}}},
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if problems := registry.ApplyPackTags(test.pack); len(problems) != 0 {
				t.Fatal(problems)
			}
			payload, err := tagsPayload()
			if err != nil {
				t.Fatal(err)
			}
			if got := fmt.Sprintf("%x", sha256.Sum256(payload)); got != test.want {
				t.Errorf("Update Tags SHA-256 = %s, want %s", got, test.want)
			}
		})
	}
}
