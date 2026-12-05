package entity

import (
	"fmt"
	"math"
	"math/rand"
	"testing"
)

func BenchmarkMobsTickNetherHerd(b *testing.B) {
	for _, n := range []int{250, 1000, 4000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			half := int32(math.Ceil(math.Sqrt(float64(n)/1000) * 256))
			w := newTestWorld()
			floor(w, -half-1, -half-1, half, half, 63, defaultState(b, "minecraft:stone"))
			rng := rand.New(rand.NewSource(2444))
			kinds := [...]MobType{TypePiglin, TypeZombifiedPiglin, TypeHoglin}
			mobs := make(Mobs, 0, n)
			for id := int32(1); len(mobs) < n; id++ {
				x, z := (rng.Float64()*2-1)*float64(half), (rng.Float64()*2-1)*float64(half)
				m := NewMob(kinds[int(id)%len(kinds)], id, x, 64, z, int64(id))
				m.OnGround = true
				m.ZombificationImmune = true
				m.barter.Immune = true
				mobs = append(mobs, m)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				for _, m := range mobs {
					m.gone = false
				}
				mobs.Tick(w, nil, nil)
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(n), "ns/mob")
		})
	}
}
