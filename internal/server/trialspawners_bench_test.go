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

func BenchmarkDropOminousItem(b *testing.B) {
	for _, item := range []string{"minecraft:firework_rocket", "minecraft:trident"} {
		b.Run(item, func(b *testing.B) {
			s, w := newBlockBenchServer(b, 0)
			spawner := &fixtureEntity{w: w, x: 4.5, y: 76, z: 4.5, tag: nbt.Compound{
				"item": nbt.Compound{"id": nbt.String(item), "count": nbt.Int(1)},
			}}
			b.ReportAllocs()
			for i := 1; b.Loop(); i++ {
				s.dropOminousItem(spawner)
				if i%64 == 0 {
					b.StopTimer()
					s.dropEntitiesIn(w)
					b.StartTimer()
				}
			}
		})
	}
}
