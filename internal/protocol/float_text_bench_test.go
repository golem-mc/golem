package protocol

import (
	"testing"

	"github.com/golem-mc/golem/nbt"
)

func BenchmarkPlainTextOfFloatName(b *testing.B) {
	for name, v := range map[string]float32{"small": 1e-4, "plain": 400.5, "large": 3e7} {
		b.Run(name, func(b *testing.B) {
			tag := nbt.NewOrderedCompound(2)
			tag.Set("translate", nbt.String("advMode.setCommand.success"))
			tag.Set("with", &nbt.List{Elem: nbt.TypeFloat, Items: []nbt.Tag{nbt.Float(v)}})
			b.ReportAllocs()
			for b.Loop() {
				_ = PlainTextOf(tag)
			}
		})
	}
}
