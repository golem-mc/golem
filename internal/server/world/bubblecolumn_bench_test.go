package world

import (
	"testing"

	"github.com/golem-mc/golem/registry"
)

func BenchmarkBubbleColumnChecks(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	b.Cleanup(func() { w.Close() })
	w.Acquire(ChunkPos{})
	const y = GroundLevel
	var columns []blockKey
	for x := int32(2); x < 16; x += 4 {
		for z := int32(2); z < 16; z += 4 {
			columns = append(columns, blockKey{x, y, z})
			w.SetBlock(x, y-1, z, stoneState)
			w.SetBlock(x, y, z, waterByLevel[0])
			for _, d := range horizontal4 {
				w.SetBlock(x+d[0], y, z+d[1], stoneState)
			}
		}
	}
	w.FlushLighting()
	p := NewPhysics(w)
	soulSand := registry.BlockSoulSand.DefaultState()
	var now int64
	b.ReportAllocs()
	for b.Loop() {
		for _, pos := range columns {
			w.SetBlock(pos.x, pos.y-1, pos.z, soulSand)
			p.NotifyChanged(pos.x, pos.y-1, pos.z, stoneState)
		}
		changes, _, _, effects := p.Tick(now + 5)
		p.RecycleTickResults(changes, effects)
		changes, _, _, effects = p.Tick(now + 20)
		grown := len(changes)
		p.RecycleTickResults(changes, effects)
		for _, pos := range columns {
			w.SetBlock(pos.x, pos.y-1, pos.z, stoneState)
			p.NotifyChanged(pos.x, pos.y-1, pos.z, soulSand)
		}
		now += 25
		changes, _, _, effects = p.Tick(now)
		if grown != len(columns) || len(changes) != len(columns) {
			b.Fatalf("grew %d and cleared %d columns, want %d each", grown, len(changes), len(columns))
		}
		p.RecycleTickResults(changes, effects)
	}
}
