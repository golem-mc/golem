package entity

import (
	"math/rand"
	"testing"
)

func BenchmarkMobsTickSniffers(b *testing.B) {
	dirt := defaultState(b, "minecraft:dirt")
	w := newTestWorld()
	floor(w, -129, -129, 128, 128, 63, dirt)
	rng := rand.New(rand.NewSource(3622))
	mobs := make(Mobs, 0, 300)
	for id := int32(1); len(mobs) < cap(mobs); id++ {
		x, z := (rng.Float64()-0.5)*256, (rng.Float64()-0.5)*256
		m := NewMob(TypeSniffer, id, x, 64, z, int64(id))
		m.Age = 0
		m.OnGround = true
		mobs = append(mobs, m)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, m := range mobs {
			m.Sniffer.digging, m.Sniffer.sniffCooldown = true, 0
		}
		mobs.Tick(w, nil, nil)
	}
}
