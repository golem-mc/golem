package world

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/registry"
)

func BenchmarkUndergroundFeature(b *testing.B) {
	for _, tc := range []struct {
		name  string
		place func(*decorRegion, [3]int32)
		want  registry.Block
	}{
		{"AmethystGeode", localDefs()["minecraft:amethyst_geode"].place, registry.BlockCalcite},
		{"UnderwaterMagma", (&OverworldGenerator{}).undergroundFeatures()["minecraft:underwater_magma"].place, registry.BlockMagmaBlock},
	} {
		b.Run(tc.name, func(b *testing.B) {
			center := newChunk(0, 0)
			center.Fill(worldMinY, 32, registry.BlockStone.DefaultState())
			pos := [3]int32{8, 0, 8}
			if tc.want == registry.BlockMagmaBlock {
				center.SetBlock(pos[0], pos[1], pos[2], registry.BlockWater.DefaultState())
			}
			snapshot := &shapedTerrain{}
			snapshot.keep(center, false)
			r := &decorRegion{src: newGoldenTerrain(), center: center, minY: worldMinY, height: worldHeight, rng: levelgen.NewWorldgenRandom(0)}
			for i := range r.near {
				r.near[i] = snapshot
			}
			tc.place(r, pos)
			var touched []*decorProto
			placed := false
			for _, p := range r.protos {
				if p == nil {
					continue
				}
				touched = append(touched, p)
				for _, section := range p.blocks {
					if section == nil {
						continue
					}
					for _, v := range section {
						if v != 0 && registry.BlockOf(v-1) == tc.want {
							placed = true
							break
						}
					}
				}
			}
			if !placed {
				b.Fatalf("fixture did not place %v", tc.want)
			}
			b.ReportAllocs()
			for b.Loop() {
				for _, p := range touched {
					*p = decorProto{}
				}
				r.rng.SetSeed(0)
				tc.place(r, pos)
			}
		})
	}
}
