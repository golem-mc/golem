package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

// BenchmarkShelfPowerEdges measures the wake and effects from each redstone
// transition with no vibration listeners nearby.
func BenchmarkShelfPowerEdges(b *testing.B) {
	s, w := newCommandBenchServer(b, 0)
	const y = world.GroundLevel
	w.SetBlock(4, y, 4, registry.BlockOakShelf.DefaultState())
	off, on := registry.BlockAir.DefaultState(), registry.BlockRedstoneBlock.DefaultState()
	old, next := off, on

	b.ReportAllocs()
	for b.Loop() {
		w.SetBlock(5, y, 4, next)
		s.blockPlacedWake(w, 5, y, 4, old)
		old, next = next, old
	}
}
