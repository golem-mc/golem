package entity

import (
	"testing"

	"github.com/golem-mc/golem/registry"
)

func BenchmarkWalkInsideStationary(b *testing.B) {
	rel := AABB{-halfSize, -halfSize, -halfSize, halfSize, halfSize, halfSize}
	visit := func(_, _, _ int32, _ uint16, _ int, _ AABB, _, _, _ float64) bool { return true }
	b.Run("air", func(b *testing.B) {
		world := newTestWorld()
		world.set(8, 64, 8, registry.BlockStone.DefaultState())
		var w World = world
		moves := []bodyMove{{fx: 8.5, fy: 65 + halfSize, fz: 8.5, tx: 8.5, ty: 65 + halfSize, tz: 8.5, axisSplit: true}}
		for b.Loop() {
			walkInside(w, moves, rel, visit)
		}
	})
	b.Run("cobwebs", func(b *testing.B) {
		world := newTestWorld()
		for x := int32(7); x <= 8; x++ {
			for z := int32(7); z <= 8; z++ {
				world.set(x, 65, z, registry.BlockCobweb.DefaultState())
			}
		}
		var w World = world
		moves := []bodyMove{{fx: 8, fy: 65 + halfSize, fz: 8, tx: 8, ty: 65 + halfSize, tz: 8, axisSplit: true}}
		for b.Loop() {
			walkInside(w, moves, rel, visit)
		}
	})
}
