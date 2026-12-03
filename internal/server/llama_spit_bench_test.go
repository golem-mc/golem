package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// BenchmarkTickLlamaSpitHit ticks a spit onto a cow from just above its hitbox.
func BenchmarkTickLlamaSpitHit(b *testing.B) {
	for _, name := range []string{"mannequin-owner", "ownerless"} {
		b.Run(name, func(b *testing.B) {
			s, w := newCommandBenchServer(b, 0)
			b.Cleanup(w.HoldEntityTicking(world.ChunkPos{}))
			y := float64(world.GroundLevel)
			cow := s.standMobArriving(s.dimensionOfWorld(w), entity.TypeCow, 4.5, y, 4.5, 1, nil, false, "", false, nil).mob
			owner := uuid.UUID{15: 1}
			s.registerMannequin(&mannequinEntity{
				mannequin: entity.NewMannequin(s.nextEntity(), 26.5, y, 4.5), w: w, uuid: owner,
			})
			if name == "ownerless" {
				owner = uuid.Nil
			}
			s.standThrown(entity.ThrownLlamaSpit, w, 4.5, y+1.6, 4.5, 0, -0.5, 0, 0, 0, 0, owner,
				1, entity.NewRolls(1), protocol.ItemStack{ItemID: int32(registry.ItemShulkerShell), Count: 1})
			it := s.thrown[0]
			start := *it.throwable
			health := cow.Health
			b.ReportAllocs()
			for b.Loop() {
				cow.Health, cow.HurtTime, cow.InvulnTicks = health, 0, 0
				*it.throwable = start
				s.tickThrowables()
			}
			if name == "mannequin-owner" && cow.Health != health-1 {
				b.Fatalf("cow health after a hit = %v, want %v", cow.Health, health-1)
			}
		})
	}
}
