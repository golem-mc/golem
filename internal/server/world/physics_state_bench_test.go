package world

import (
	"testing"

	"github.com/golem-mc/golem/registry"
)

// BenchmarkRepeaterUse cycles a locked repeater through its four delays.
func BenchmarkRepeaterUse(b *testing.B) {
	w, err := NewWorld(b.TempDir(), NewFlatGenerator())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = w.Close() })
	w.Acquire(ChunkPos{})
	w.SetBlock(8, GroundLevel, 8, registry.MustState("minecraft:repeater", map[string]string{"facing": "east", "locked": "true"}))
	p := NewPhysics(w)
	b.ReportAllocs()
	for b.Loop() {
		p.UseBlock(8, GroundLevel, 8, "")
	}
}

// BenchmarkRepeaterShapeUpdateBelow is a downward shape update on a repeater
// whose floor still carries it.
func BenchmarkRepeaterShapeUpdateBelow(b *testing.B) {
	w, err := NewWorld(b.TempDir(), NewFlatGenerator())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = w.Close() })
	w.Acquire(ChunkPos{})
	state := registry.MustState("minecraft:repeater", map[string]string{"facing": "east"})
	w.SetBlock(8, GroundLevel, 8, state)
	p := NewPhysics(w)
	var changes []BlockChange
	b.ReportAllocs()
	for b.Loop() {
		changes = changes[:0]
		p.repeaterShapeUpdate(8, GroundLevel, 8, [3]int32{0, 1, 0}, state, &changes)
	}
}

func BenchmarkShapeUpdate(b *testing.B) {
	benchmarkBlockUpdate(b, func(p *Physics, changes *[]BlockChange) {
		p.shapeUpdateBody(8, 80, 8, [3]int32{0, 1, 0}, changes)
	})
}

func BenchmarkNeighborUpdate(b *testing.B) {
	stone := registry.BlockStone.DefaultState()
	benchmarkBlockUpdate(b, func(p *Physics, changes *[]BlockChange) {
		p.updateAsNeighborBody(8, 80, 8, changes, false, airState, stone, [3]int32{0, -1, 0}, combinedUpdate)
	})
}

func benchmarkBlockUpdate(b *testing.B, update func(*Physics, *[]BlockChange)) {
	for _, block := range []registry.Block{registry.BlockAir, registry.BlockStone, registry.BlockWater} {
		b.Run(block.Name(), func(b *testing.B) {
			w := newTestWorld(b, NewFlatGenerator())
			b.Cleanup(func() { _ = w.Close() })
			w.Acquire(ChunkPos{})
			w.SetBlock(8, 79, 8, registry.BlockStone.DefaultState())
			w.SetBlock(8, 80, 8, block.DefaultState())
			p := NewPhysics(w)
			var changes []BlockChange
			// A repeated water notification sees an already booked fluid tick.
			update(p, &changes)
			b.ReportAllocs()
			for b.Loop() {
				changes = changes[:0]
				update(p, &changes)
			}
		})
	}
}
