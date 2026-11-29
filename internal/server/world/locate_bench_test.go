package world

import "testing"

func BenchmarkLocateVillageFresh(b *testing.B) {
	ids := []string{"minecraft:village_plains", "minecraft:village_desert", "minecraft:village_savanna", "minecraft:village_snowy", "minecraft:village_taiga"}
	for b.Loop() {
		g := NewOverworldGenerator(5)
		g.NearestStructure(ids, 0, 64, 0, 100)
	}
}
