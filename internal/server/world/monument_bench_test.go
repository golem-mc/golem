package world

import "testing"

func BenchmarkMonumentChunkGenerate(b *testing.B) {
	// Exclude process-wide lazy registry and feature-table initialization.
	NewOverworldGenerator(-7343414273836990780).Generate(newChunk(111, 110))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		NewOverworldGenerator(-7343414273836990780).Generate(newChunk(111, 110))
	}
}

func BenchmarkMonumentSurroundingBiomes(b *testing.B) {
	for _, site := range []struct {
		name   string
		x, z   int32
		accept bool
	}{{"accepted", -71, -15, true}, {"rejected", -87, -90, false}} {
		b.Run(site.name, func(b *testing.B) {
			ctx := &structureContext{g: NewOverworldGenerator(0), chunkX: site.x, chunkZ: site.z}
			if _, _, ok := (monumentStructure{}).generationPoint(ctx); ok != site.accept {
				b.Fatalf("generationPoint = %v", ok)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if _, _, ok := (monumentStructure{}).generationPoint(ctx); ok != site.accept {
					b.Fatalf("generationPoint = %v", ok)
				}
			}
		})
	}
}
