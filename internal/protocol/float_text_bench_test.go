package protocol

import "testing"

func BenchmarkTextPlainFloatArgument(b *testing.B) {
	for name, v := range map[string]float32{"small": 1e-4, "plain": 400.5, "large": 3e7} {
		b.Run(name, func(b *testing.B) {
			text := Text{Translate: "commands.spreadplayers.success.entities", With: []Text{{Text: "1"}, {Float: &v}, {Float: &v}, {Float: &v}}}
			b.ReportAllocs()
			for b.Loop() {
				_ = text.Plain()
			}
		})
	}
}
