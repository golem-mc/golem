package entity

import (
	"testing"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func BenchmarkMobsTickEndermites(b *testing.B) {
	w := newTestWorld()
	floor(w, -12, -12, 32, 24, 63, defaultState(b, "minecraft:stone"))
	mobs := make(Mobs, 0, 32)
	for i := range 32 {
		id := int32(i + 1)
		m := NewMob(TypeEndermite, id, float64(i%8)*3+0.5, 64, float64(i/8)*3+0.5, int64(id))
		m.OnGround = true
		m.Persistence = true
		m.SetAttributes(m.BuildAttributes(nbt.List{}))
		m.attrs.SetBase(registry.AttributeMovementSpeed, 0)
		mobs = append(mobs, m)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		mobs.Tick(w, nil, nil)
	}
}
