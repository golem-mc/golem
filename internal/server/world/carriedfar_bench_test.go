package world

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func BenchmarkCarriedFarChunks(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	hive, err := nbt.ParseOrderedSNBT(`{bees:[{entity_data:{id:"minecraft:bee"},ticks_in_hive:1,min_ticks_in_hive:2400}]}`)
	if err != nil {
		b.Fatal(err)
	}
	for i := range int32(400) {
		pos := ChunkPos{X: i % 20, Z: i / 20}
		w.Acquire(pos)
		b.Cleanup(func() { w.Release(pos) })
		x, z := pos.X<<4, pos.Z<<4
		w.SetBlock(x, GroundLevel, z, registry.BlockVault.DefaultState())
		w.SetBlockEntityTag(x, GroundLevel, z, "minecraft:vault", nbt.Compound{})
		w.SetBlock(x+1, GroundLevel, z, registry.BlockTrialSpawner.DefaultState())
		w.SetBlockEntityTag(x+1, GroundLevel, z, "minecraft:trial_spawner", nbt.Compound{})
		w.SetBlock(x+2, GroundLevel, z, registry.BlockBeeNest.DefaultState())
		w.SetBlockEntityTag(x+2, GroundLevel, z, "minecraft:beehive", hive)
	}
	if got := len(w.AppendVaults(nil, w.AppendTickingChunks(nil))); got != 400 {
		b.Fatalf("%d vaults, want 400", got)
	}
	ticks := func(ChunkPos) bool { return false }
	var chunks []ChunkPos
	var spawners []TrialSpawnerAt
	var vaults []VaultAt
	var hives []BeehiveAt
	b.ReportAllocs()
	for b.Loop() {
		chunks = slices.DeleteFunc(w.AppendTickingChunks(chunks[:0]), func(pos ChunkPos) bool { return !ticks(pos) })
		spawners = w.AppendTrialSpawners(spawners[:0], chunks)
		hives = w.AppendBeehives(hives[:0], chunks)
		w.TickEndGatewaysIn(2400, chunks)
		vaults = w.AppendVaults(vaults[:0], chunks)
	}
	if len(spawners)+len(vaults)+len(hives) != 0 {
		b.Fatal("filtered chunks were read")
	}
}
