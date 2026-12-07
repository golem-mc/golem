package server

import (
	"testing"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func BenchmarkTickTrialSpawnersPeaceful(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	state, ok := registry.WithProps(registry.BlockTrialSpawner.DefaultState(),
		registry.PropValue{P: registry.PropTrialSpawnerState, V: "waiting_for_players"})
	if !ok {
		b.Fatal("no waiting trial spawner state")
	}
	for i := range 100 {
		x, z := int32(i%10)*4-20, int32(i/10)*4-20
		w.SetBlock(x, 64, z, state)
		w.SetBlockEntityTag(x, 64, z, "minecraft:trial_spawner", nbt.Compound{
			"spawn_data": nbt.Compound{"entity": nbt.Compound{"id": nbt.String("minecraft:zombie")}},
		})
	}
	w.SetDifficulty(0)
	dim := s.allDims()[0]
	host := &spawnerHost{s: s, dim: dim}
	dim.carriedChunkBuf = w.AppendTickingChunks(nil)
	s.tickTrialSpawners(dim, host, 1000)
	if len(w.AppendTrialSpawners(nil, w.AppendTickingChunks(nil))) != 100 {
		b.Fatalf("%d trial spawners", len(w.AppendTrialSpawners(nil, w.AppendTickingChunks(nil))))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		s.tickTrialSpawners(dim, host, int64(1001+i))
	}
}
