package world

import (
	"testing"

	"github.com/golem-mc/golem/registry"
)

// BenchmarkBiomeBlockEnvironment visits an egg, two flowers and a rooted
// heart whose environment leaves their states unchanged.
func BenchmarkBiomeBlockEnvironment(b *testing.B) {
	for _, name := range []string{"dimension", "biome"} {
		b.Run(name, func(b *testing.B) {
			attributes := map[string]registry.EnvFloatEntry{
				"minecraft:gameplay/turtle_egg_hatch_chance": {Value: 0},
				"minecraft:gameplay/eyeblossom_open":         {Value: 0},
				"minecraft:gameplay/creaking_active":         {Value: 0},
			}
			if name == "biome" {
				registry.ApplyPackBiomeEnvAttributes(map[string]map[string]registry.EnvFloatEntry{"minecraft:plains": attributes})
				b.Cleanup(func() { registry.ApplyPackBiomeEnvAttributes(nil) })
			}
			w := newTestWorld(b, NewFlatGenerator())
			b.Cleanup(func() { _ = w.Close() })
			w.setEnvironment(registry.EnvDimension{Attributes: attributes})
			w.Acquire(ChunkPos{})
			p := NewPhysics(w)

			const x, y = 8, GroundLevel
			states := [...]uint16{
				registry.BlockTurtleEgg.DefaultState(),
				registry.BlockClosedEyeblossom.DefaultState(),
				registry.BlockPottedClosedEyeblossom.DefaultState(),
			}
			for z, state := range states {
				w.SetBlock(x, y, int32(z), state)
			}
			heart, _ := registry.WithProp(registry.BlockCreakingHeart.DefaultState(), registry.PropCreakingHeartState, "dormant")
			log := registry.BlockPaleOakLog.DefaultState()
			w.SetBlock(x, y-1, 3, log)
			w.SetBlock(x, y, 3, heart)
			w.SetBlock(x, y+1, 3, log)

			var changes []BlockChange
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				for z, state := range states {
					p.randomVisit(x, y, int32(z), state, &changes, nil)
				}
				CreakingHeartNextState(w, heart, x, y, 3, false)
			}
		})
	}
}
