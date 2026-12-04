package entity

import (
	"testing"

	"github.com/golem-mc/golem/nbt"
)

func BenchmarkMobStepAgainstWall(b *testing.B) {
	w := newTestWorld()
	floor(w, -2, -2, 4, 4, 63, defaultState(b, "minecraft:stone"))
	w.set(2, 64, 0, defaultState(b, "minecraft:stone"))
	w.set(2, 65, 0, defaultState(b, "minecraft:stone"))
	m := NewMob(TypeChicken, 1, 1.5, 64, 0.5, 1)
	m.SetAttributes(m.BuildAttributes(nbt.List{}))
	b.ReportAllocs()
	for b.Loop() {
		m.X, m.Y, m.OnGround, m.VX, m.VY = 1.5, 64, true, 1, 0
		m.step(w, nil, nil)
	}
}
