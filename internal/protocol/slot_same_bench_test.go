package protocol

import (
	"slices"
	"testing"
)

var sameRawBenchSink bool

func buildDecoratedRawStack() ItemStack {
	stack := ItemStack{ItemID: 1, Count: 1}
	stack.SetItemName(Text{Text: "Relic"})
	stack.SetRarity(2)
	stack.SetItemModel("minecraft:diamond_sword")
	stack.SetTooltipStyle("minecraft:fancy")
	stack.SetGlider()
	stack.SetDyedColor(0x336699)
	stack.SetPotionDurationScale(1.5)
	stack.SetMapID(42)
	stack.SetMaxStackSize(16)
	stack.SetInstrument(1)
	stack.SetTrim(1, 2)
	stack.SetLore([]Text{{Text: "line one"}, {Text: "line two"}})
	return stack
}

func BenchmarkSameRawStackComponents(b *testing.B) {
	base := buildDecoratedRawStack()
	shared := base
	separate := buildDecoratedRawStack()
	reversed := buildDecoratedRawStack()
	slices.Reverse(reversed.Raw)

	fixtures := []struct {
		name  string
		other ItemStack
	}{
		{"shared", shared},
		{"separate", separate},
		{"reversed", reversed},
	}

	for _, fixture := range fixtures {
		b.Run(fixture.name, func(b *testing.B) {
			a, other := base, fixture.other
			if !a.SamePtr(&other) {
				b.Fatal("expected identical stacks")
			}
			b.ReportAllocs()
			for b.Loop() {
				sameRawBenchSink = a.SamePtr(&other)
			}
		})
	}
}
