package entity

import (
	"testing"

	"github.com/golem-mc/golem/registry"
)

func BenchmarkArmorStandStepInFire(b *testing.B) {
	w := newTestWorld()
	w.set(0, 63, 0, registry.BlockNetherrack.DefaultState())
	w.set(0, 64, 0, registry.BlockFire.DefaultState())
	s := NewArmorStand(1, 0.5, 64, 0.5)
	// Keep the stand alive while contact renews its fire every tick.
	s.Invulnerable = true
	s.Attributes().SetBase(registry.AttributeBurningTime, 0.25)
	s.Step(w)

	b.ReportAllocs()
	for b.Loop() {
		s.Step(w)
	}
	if s.FireTicks <= 0 {
		b.Fatal("the stand stopped burning")
	}
}
