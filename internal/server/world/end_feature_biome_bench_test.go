package world

import "testing"

func BenchmarkEndFeatureBiome(b *testing.B) {
	const chunkX, chunkZ = 100, 100
	g := NewEndGenerator(5)
	for dz := int32(-1); dz <= 1; dz++ {
		for dx := int32(-1); dx <= 1; dx++ {
			g.chunkBiome(chunkX+dx, chunkZ+dz)
		}
	}

	b.ReportAllocs()
	i := int32(0)
	for b.Loop() {
		x := chunkX*sectionSize + i%sectionSize
		z := chunkZ*sectionSize + (i/sectionSize)%sectionSize
		y := 45 + (i/(sectionSize*sectionSize))%64
		g.featureBiome(x, y, z)
		i++
	}
}
