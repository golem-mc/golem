package entity

import "testing"

func BenchmarkMobsTickBreezes(b *testing.B) {
	w := newTestWorld()
	floor(w, -70, -70, 70, 70, 63, defaultState(b, "minecraft:stone"))
	mobs := make(Mobs, 0, 16)
	for i := range 16 {
		mobs = append(mobs, NewMob(TypeBreeze, int32(i+1),
			float64(i%4)*16-24, 64, float64(i/4)*16-24, int64(i+1)))
	}
	players := []Player{survivor(1, 12.5)}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		mobs.Tick(w, players, nil)
	}
}

func BenchmarkBreezeCanLongJumpInShallowWater(b *testing.B) {
	m, view := breezeScene(b)
	w := view.w.(testWorld)
	floor(w, -1, -1, 1, 1, 64, defaultState(b, "minecraft:water"))
	m.updateMobFluids(w)
	target := &view.players[0]
	target.X = 8.5

	b.ReportAllocs()
	for b.Loop() {
		m.Breeze.hasJumpTarget = false
		m.breezeCanLongJump(view, target)
	}
}
