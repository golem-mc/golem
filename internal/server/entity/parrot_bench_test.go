package entity

import (
	"math/rand"
	"testing"
)

func BenchmarkNoAIParrotImitationTick(b *testing.B) {
	w := newTestWorld()
	rng := rand.New(&cureZeroSource{})
	var parrots [8]*Mob
	var herd Mobs
	for i := range parrots {
		id := int32(2*i + 1)
		x := float64(i * 2)
		m := NewMob(TypeParrot, id, x, 64, 0, int64(id))
		m.NoAI = true
		m.SetParrotSoundRandom(rng)
		parrots[i] = m
		herd = append(herd, m, NewMob(TypeCreeper, id+1, x, 64, 5, int64(id+1)))
	}
	for i := range 1024 {
		id := int32(len(herd) + 1)
		herd = append(herd, NewMob(TypeCreeper, id, float64(100+i%32*4), 64, float64(i/32*4), int64(id)))
	}
	grid := takePushGrid(len(herd), nil)
	defer grid.release()
	grid.build(herd)
	for _, m := range parrots {
		m.push = grid
	}
	var tick tickView
	var events []MobEvent
	b.ReportAllocs()
	for b.Loop() {
		for _, m := range parrots {
			events = m.tickInto(events[:0], &tick, w, nil, herd)
		}
	}
}
