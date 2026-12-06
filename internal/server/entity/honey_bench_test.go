package entity

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func honeyBenchWall() testWorld {
	w := newTestWorld()
	for y := int32(80); y <= 120; y++ {
		w.set(1, y, 0, registry.BlockHoneyBlock.DefaultState())
	}
	return w
}

func BenchmarkMannequinEnvironmentHoney(b *testing.B) {
	w := honeyBenchWall()
	m := NewMannequin(1, 0.76, 100.5, 0.5)
	hurt := func(float64, registry.DamageType) {}
	b.ReportAllocs()
	for b.Loop() {
		m.SetPos(0.76, 100.5, 0.5)
		m.VX, m.VY, m.VZ = 0, -0.3, 0
		m.OnGround = false
		if _, _, slid := m.EnvironmentStep(w, player.Position{X: 0.76, Y: 100.8, Z: 0.5}, hurt, func(int32, int32, int32) {}, func(int32, int32, int32) {}); !slid {
			b.Fatal("the mannequin did not slide")
		}
	}
}

func BenchmarkOrbStepHoney(b *testing.B) {
	w := honeyBenchWall()
	o := NewOrb(1, 0.7, 100.5, 0.5, 0, -0.3, 0, 1, 1)
	b.ReportAllocs()
	for b.Loop() {
		o.SetPos(0.7, 100.5, 0.5)
		o.VX, o.VY, o.VZ = 0.2, -0.3, 0
		o.OnGround, o.fallDistance, o.Age = false, 5, 0
		o.Step(w, nil, nil)
		if o.fallDistance != 0 {
			b.Fatal("the orb did not slide")
		}
	}
}

func BenchmarkFallingBlockStepHoney(b *testing.B) {
	w := honeyBenchWall()
	f := NewFallingBlock(1, 0.52, 100.5, 0.5, 0, -0.3, 0, registry.BlockSand.DefaultState(), 1)
	b.ReportAllocs()
	for b.Loop() {
		f.SetPos(0.52, 100.5, 0.5)
		f.VX, f.VY, f.VZ = 0, -0.3, 0
		f.OnGround, f.FallDistance, f.Time, f.Dead = false, 5, 1, false
		f.Step(w)
		if f.FallDistance != 0 {
			b.Fatal("the falling block did not slide")
		}
	}
}
