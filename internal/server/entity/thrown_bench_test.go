package entity

import "testing"

// BenchmarkFireballStep measures the flight tick of a burning fireball in air.
func BenchmarkFireballStep(b *testing.B) {
	w := newTestWorld()
	p := NewThrown(1, ThrownLargeFireball, 0, 65, 0, .25, 0, 0, 0, 1)
	b.ReportAllocs()
	for b.Loop() {
		p.X, p.Y, p.Z = 0, 65, 0
		p.VX, p.VY, p.VZ = .25, 0, 0
		p.FireTicks = 50
		p.Step(w, nil, nil)
	}
	if p.Dead {
		b.Fatal("fireball hit something")
	}
}

func BenchmarkFireballWaterStep(b *testing.B) {
	w := newTestWorld()
	w.set(0, 65, 0, defaultState(b, "minecraft:water"))
	p := NewThrown(1, ThrownLargeFireball, .5, 65.2, .5, 0, 0, 0, 0, 1)
	b.ReportAllocs()
	for b.Loop() {
		p.FireTicks = 50
		p.Step(w, nil, nil)
	}
	if p.Dead || p.FireTicks != 20 {
		b.Fatal("fireball did not douse and reignite")
	}
}

func BenchmarkThrownWaterStep(b *testing.B) {
	benchmarkThrownWaterStep(b, ThrownSnowball, 0)
}

func BenchmarkThrownWaterStepBurningWitherSkull(b *testing.B) {
	benchmarkThrownWaterStep(b, ThrownWitherSkull, 50)
}

func benchmarkThrownWaterStep(b *testing.B, kind ThrownKind, fireTicks int) {
	w := newTestWorld()
	water := defaultState(b, "minecraft:water")
	for x := int32(-1); x <= 1; x++ {
		for y := int32(64); y <= 67; y++ {
			for z := int32(-1); z <= 1; z++ {
				w.set(x, y, z, water)
			}
		}
	}
	p := NewThrown(1, kind, 0, 65, 0, .25, .3, .15, 0, 1)
	p.Step(w, nil, nil)
	b.ReportAllocs()
	for b.Loop() {
		p.X, p.Y, p.Z = 0, 65, 0
		p.VX, p.VY, p.VZ = .25, .3, .15
		p.FireTicks = fireTicks
		p.Step(w, nil, nil)
	}
	if p.Dead {
		b.Fatal("projectile hit something")
	}
	if p.FireTicks != 0 {
		b.Fatalf("submerged projectile still has %d fire ticks", p.FireTicks)
	}
}

func BenchmarkThrownBulletStep(b *testing.B) {
	for _, tc := range []struct {
		name string
		fire int
	}{{"unlit", 0}, {"burning", 40}} {
		b.Run(tc.name, func(b *testing.B) {
			w := newTestWorld()
			p := NewThrown(1, ThrownShulkerBullet, 0, 65, 0, .1, 0, 0, 0, 1)
			b.ReportAllocs()
			for b.Loop() {
				p.X, p.Y, p.Z = 0, 65, 0
				p.VX, p.VY, p.VZ = .1, 0, 0
				p.Dead, p.FireTicks = false, tc.fire
				p.Step(w, nil, nil)
			}
		})
	}
}
