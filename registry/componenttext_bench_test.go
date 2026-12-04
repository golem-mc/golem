package registry

import (
	"testing"

	"github.com/golem-mc/golem/nbt"
)

func BenchmarkFuzzyTextComponent(b *testing.B) {
	for _, fixture := range []struct {
		name   string
		fields nbt.Compound
	}{
		{"storage", nbt.Compound{"type": nbt.String("nbt"), "nbt": nbt.String("value"), "storage": nbt.String("minecraft:test")}},
		{"player", nbt.Compound{"type": nbt.String("object"), "player": nbt.String("Steve")}},
	} {
		b.Run(fixture.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if !ComponentDecodes(fixture.fields) {
					b.Fatal("component refused")
				}
			}
		})
	}
}
