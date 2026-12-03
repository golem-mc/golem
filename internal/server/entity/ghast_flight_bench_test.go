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

func BenchmarkGhastlingIdleFlight(b *testing.B) {
	for _, tc := range []struct {
		name  string
		homeZ int32
	}{
		{"near_home", 0},
		{"draws_rejected", -38},
	} {
		b.Run(tc.name, func(b *testing.B) {
			m := NewMob(TypeHappyGhast, 1, 0.5, 96, 0.5, 1)
			m.SetBaby(true)
			m.RestrictTo(0, 96, tc.homeZ, 32)
			view := &tickView{w: newTestWorld()}
			b.ReportAllocs()
			for b.Loop() {
				m.stopSeeking()
				m.ai.tick(view, 0)
			}
		})
	}
}
