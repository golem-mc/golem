package entity

import (
	"fmt"
	"math"
	"testing"
)

func BenchmarkMobsTickEndermenHerd(b *testing.B) {
	for _, n := range []int{250, 1000, 4000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			w := newTestWorld()
			half := int32(math.Sqrt(float64(n)/1000) * 256)
			floor(w, -half, -half, half, half, 63, defaultState(b, "minecraft:end_stone"))
			mobs := make(Mobs, 0, n)
			side := int(math.Ceil(math.Sqrt(float64(n))))
			step := float64(2*half) / float64(side)
			for i := range n {
				x := float64(-half) + (float64(i%side)+0.5)*step
				z := float64(-half) + (float64(i/side)+0.5)*step
				mobs = append(mobs, NewMob(TypeEnderman, int32(i+1), x, 64, z, int64(i+1)))
			}
			var events []MobEvent
			var paths MobPathScratch
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				events = mobs.TickInto(events, w, nil, nil, nil, nil, nil, &paths)
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(n), "ns/mob")
		})
	}
}
