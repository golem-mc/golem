package entity

import (
	"testing"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func BenchmarkGhastFlightControls(b *testing.B) {
	b.Run("ghast", func(b *testing.B) {
		w := newTestWorld()
		m := NewMob(TypeGhast, 1, 0, 64, 0, 1)
		m.SetAttributes(m.BuildAttributes(nbt.List{}))
		m.attrs.Instance(registry.AttributeFlyingSpeed)
		target := mobNav{flyActive: true, flyX: 6, flyY: 66, flyZ: 2}
		b.ReportAllocs()
		for b.Loop() {
			m.flyGhastControl(&target, w)
		}
	})
	b.Run("ghastling", func(b *testing.B) {
		m := NewMob(TypeHappyGhast, 1, 0, 64, 0, 1)
		m.SetBaby(true)
		m.SetAttributes(m.BuildAttributes(nbt.List{}))
		m.attrs.Instance(registry.AttributeFlyingSpeed)
		b.ReportAllocs()
		for b.Loop() {
			m.flyInput(1, 2)
		}
	})
}
