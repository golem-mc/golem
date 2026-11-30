package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// BenchmarkRungBell measures the search and swing near a herd, with and without a raider.
func BenchmarkRungBell(b *testing.B) {
	for _, name := range []string{"Farm", "Raid"} {
		b.Run(name, func(b *testing.B) {
			s, w := newBlockBenchServer(b, 1)
			dim := s.dimensionOfWorld(w)
			w.SetBlock(0, 64, 0, registry.MustState("minecraft:bell", nil))
			be := w.EnsureBlockEntity(0, 64, 0, world.KindBell)
			for i := range 32 {
				m := entity.NewMob(entity.TypeCow, s.nextEntity(), float64(i%8)+2.5, 64, float64(i/8)+2.5, int64(i+1))
				s.addMob(&mobEntity{mob: m, w: w, uuid: uuid.New()})
			}
			var raider *entity.Mob
			if name == "Raid" {
				raider = entity.NewMob(entity.TypePillager, s.nextEntity(), 2.5, 64, 0.5, 1)
				s.addMob(&mobEntity{mob: raider, w: w, uuid: uuid.New()})
			}
			b.ReportAllocs()
			for b.Loop() {
				be.UseLive(func(b *world.BlockEntity) { b.Bell = world.BellState{} })
				s.bellRung(w, 0, 64, 0)
				for range 55 {
					s.tickBell(dim, be)
				}
				if raider != nil {
					raider.RemoveEffect(registry.MobEffectGlowing)
				}
			}
		})
	}
}
