package entity

import (
	"testing"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/registry"
)

// BenchmarkMobsTickFenceTiedCatRelaxing ticks a cat between a sleeping
// owner and its leash knot for the first half of a sleep.
func BenchmarkMobsTickFenceTiedCatRelaxing(b *testing.B) {
	w := seatWorld{newTestWorld()}
	floor(w.testWorld, -4, -4, 12, 12, 63, defaultState(b, "minecraft:stone"))
	w.set(4, 64, 5, registry.MustState("minecraft:red_bed", map[string]string{
		"part": "head", "facing": "south", "occupied": "true",
	}))
	w.set(4, 64, 4, registry.MustState("minecraft:red_bed", map[string]string{
		"part": "foot", "facing": "south", "occupied": "true",
	}))
	w.set(9, 64, 5, defaultState(b, "minecraft:oak_fence"))
	players := []Player{{EntityID: 1, UUID: uuid.UUID{1}, X: 4.5, Y: 64.6875, Z: 5.5, Sleeping: true}}
	holders := []LeashHolder{{EntityID: 3, X: 9.5, Y: 64.375, Z: 5.5, Width: 0.375, Height: 0.5,
		Present: true, SameLevel: true, Knot: true}}
	var paths MobPathScratch
	var events []MobEvent

	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		cat := NewMob(TypeCat, 2, 5.5, 64, 5.5, 1)
		cat.TameTo(players[0].UUID)
		cat.Tamable.OrderedToSit = false
		cat.LeashHolderID = holders[0].EntityID
		mobs := Mobs{cat}
		b.StartTimer()
		for range 50 {
			events = mobs.TickInto(events, w, players, holders, nil, nil, nil, &paths)
		}
	}
}
