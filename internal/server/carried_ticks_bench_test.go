package server

import (
	"testing"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func BenchmarkTickCarriedBlockEntities(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	waiting, ok := registry.WithProps(registry.BlockTrialSpawner.DefaultState(),
		registry.PropValue{P: registry.PropTrialSpawnerState, V: "waiting_for_players"})
	if !ok {
		b.Fatal("no waiting trial spawner state")
	}
	w.SetDifficulty(2)
	for i := range 100 {
		x, z := int32(i%10)*4-20, int32(i/10)*4-20
		w.SetBlock(x, 64, z, waiting)
		w.SetBlockEntityTag(x, 64, z, "minecraft:trial_spawner", nbt.Compound{
			"spawn_data": nbt.Compound{"entity": nbt.Compound{"id": nbt.String("minecraft:zombie")}},
		})
		w.SetBlock(x+1, 64, z, registry.BlockVault.DefaultState())
		w.SetBlockEntityTag(x+1, 64, z, "minecraft:vault", nbt.Compound{})
		w.SetBlock(x+2, 64, z, registry.BlockBeeNest.DefaultState())
		w.SetBlockEntityTag(x+2, 64, z, "minecraft:beehive", nbt.Compound{})
	}
	for range 40 {
		w.TickTime()
		s.tickBlockEntities()
	}
	if len(w.TickingCarriedOfKind("minecraft:trial_spawner")) != 100 || len(w.TickingCarriedOfKind("minecraft:vault")) != 100 {
		b.Fatal("carried block entities missing")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		w.TickTime()
		s.tickBlockEntities()
	}
}
