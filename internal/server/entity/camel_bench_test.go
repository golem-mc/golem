package entity

import (
	"math/rand"
	"testing"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// BenchmarkMobsTickCamels steps a herd of three hundred camels, a third of
// them sitting, with no players about, through a tick: the camel goals and
// pose rules each of them runs.
func BenchmarkMobsTickCamels(b *testing.B) {
	stone := defaultState(b, "minecraft:stone")
	w := newTestWorld()
	floor(w, -129, -129, 128, 128, 63, stone)
	rng := rand.New(rand.NewSource(3620))
	mobs := make(Mobs, 0, 300)
	for id := int32(1); len(mobs) < cap(mobs); id++ {
		x, z := (rng.Float64()-0.5)*256, (rng.Float64()-0.5)*256
		m := NewMob(TypeCamel, id, x, 64, z, int64(id))
		if id%3 == 0 {
			m.SetMetadataCamelLastPose(-1)
		}
		mobs = append(mobs, m)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		mobs.Tick(w, nil, nil)
	}
}

// BenchmarkMobsTickRiddenCamels includes travel and player collision handling
// for sixty-four saddled camels, each carrying one player.
func BenchmarkMobsTickRiddenCamels(b *testing.B) {
	w := newTestWorld()
	floor(w, -2, -2, 66, 66, 63, defaultState(b, "minecraft:stone"))
	mobs := make(Mobs, 64)
	players := make([]Player, len(mobs))
	for i := range mobs {
		m := NewMob(TypeCamel, int32(i+1), float64(i%8)*8+0.5, 64, float64(i/8)*8+0.5, int64(i))
		m.GameTime, m.OnGround = 1000, true
		m.Horse.Saddle = saddleStack()
		m.Board(uuid.New())
		m.Horse.RiderID = int32(1000 + i)
		x, y, z := PlayerSeat(m, 0)
		players[i] = Player{EntityID: m.Horse.RiderID, X: x, Y: y, Z: z, Passenger: true, Pushable: true}
		mobs[i] = m
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		mobs.Tick(w, players, nil)
	}
}

func BenchmarkCamelPassengerSeats(b *testing.B) {
	for _, tc := range []struct {
		name  string
		scale float64
		mobs  bool
	}{
		{"standing", 1, false},
		{"scaled sitting down", 2, false},
		{"standing mobs", 1, true},
		{"scaled sitting down mobs", 2, true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			m := NewMob(TypeCamel, 1, 0.5, 64, 0.5, 1)
			if tc.mobs {
				m.Passengers = []*Mob{NewMob(TypeZombie, 2, 0.5, 64, 0.5, 2), NewMob(TypeCow, 3, 0.5, 64, 0.5, 3)}
			} else {
				m.Board(uuid.New())
				m.Horse.RiderID, m.Horse.ExtraRiderIDs = 2, []int32{3}
			}
			m.SetMetadataGameTime(1000)
			if tc.scale != 1 {
				m.SetAttributes(m.BuildAttributes(nbt.List{}))
				m.Attributes().SetBase(registry.AttributeScale, tc.scale)
				m.SetMetadataCamelLastPose(-980)
			}
			b.ReportAllocs()
			for b.Loop() {
				if tc.mobs {
					for _, p := range m.Passengers {
						riderSeat(m, p)
					}
					continue
				}
				PlayerSeat(m, 0)
				PlayerSeat(m, 1)
			}
		})
	}
}
