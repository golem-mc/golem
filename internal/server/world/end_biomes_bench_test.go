package world

import "testing"

func BenchmarkEndDecorationBiomes(b *testing.B) {
	g := NewEndGenerator(5)
	g.possibleBiomes(100, 100)
	b.ReportAllocs()
	var n int
	for b.Loop() {
		p := g.possibleBiomes(100, 100)
		for _, v := range p {
			if v {
				n++
			}
		}
	}
	if n == 0 {
		b.Fatal("no biomes")
	}
}
