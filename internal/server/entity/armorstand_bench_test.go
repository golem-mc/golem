package entity

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/registry"
)

func BenchmarkArmorStandStepInFire(b *testing.B) {
	benchmarkArmorStandStepInFire(b, false)
}

func BenchmarkArmorStandStepInFireWithSlowFalling(b *testing.B) {
	benchmarkArmorStandStepInFire(b, true)
}

func benchmarkArmorStandStepInFire(b *testing.B, slowFalling bool) {
	w := newTestWorld()
	w.set(0, 63, 0, registry.BlockNetherrack.DefaultState())
	w.set(0, 64, 0, registry.BlockFire.DefaultState())
	s := NewArmorStand(1, 0.5, 64, 0.5)
	// Keep the stand alive while contact renews its fire every tick.
	s.Invulnerable = true
	s.Attributes().SetBase(registry.AttributeBurningTime, 0.25)
	if slowFalling {
		if _, ok := s.AddEffect(effect.Instance{ID: registry.MobEffectSlowFalling, Duration: effect.Infinite}); !ok {
			b.Fatal("the stand refused Slow Falling")
		}
	}
	s.Step(w)

	b.ReportAllocs()
	for b.Loop() {
		s.Step(w)
	}
	if s.FireTicks <= 0 {
		b.Fatal("the stand stopped burning")
	}
	if slowFalling && !s.HasEffect(registry.MobEffectSlowFalling) {
		b.Fatal("the stand lost Slow Falling")
	}
}
