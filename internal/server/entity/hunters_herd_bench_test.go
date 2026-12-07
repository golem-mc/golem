package entity

import (
	"math/rand"
	"testing"
)

func BenchmarkMobsTickHuntersInWideHerd(b *testing.B) {
	w := newTestWorld()
	floor(w, -1100, -1100, 1100, 1100, 63, defaultState(b, "minecraft:stone"))
	rng := rand.New(rand.NewSource(2621))
	mobs := make(Mobs, 0, 450)
	id := int32(1)
	for i := range 150 {
		m := NewMob(TypeZombie, id, float64(i%13*4), 64, float64(i/13*4), int64(id))
		m.OnGround = true
		mobs = append(mobs, m)
		id++
	}
	for len(mobs) < 450 {
		x, z := (rng.Float64()*2-1)*1000, (rng.Float64()*2-1)*1000
		if x*x+z*z < 200*200 {
			continue
		}
		m := NewMob(TypeVillager, id, x, 64, z, int64(id))
		m.OnGround = true
		m.NoAI = true
		mobs = append(mobs, m)
		id++
	}
	for range 5 {
		mobs.Tick(w, nil, nil)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, m := range mobs {
			m.gone = false
		}
		mobs.Tick(w, nil, nil)
	}
}
