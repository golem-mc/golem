package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/google/uuid"
)

// BenchmarkTickArrowsImpact lands three hundred loaded arrows on the flat
// world's ground per tick, including the deferred impact sounds. Resetting
// the flight before each tick keeps the same arrows and held chunk in use.
func BenchmarkTickArrowsImpact(b *testing.B) {
	for _, sound := range []string{"entity.arrow.hit", "block.bell.use"} {
		b.Run(sound, func(b *testing.B) {
			cfg := config.Default()
			cfg.OnlineMode = false
			cfg.LevelName = b.TempDir()
			cfg.LevelType = TestFlatLevelType
			s, err := newServer(cfg, 1)
			if err != nil {
				b.Fatal(err)
			}
			w := s.world
			pos := world.ChunkPos{}
			w.Acquire(pos)
			b.Cleanup(func() {
				w.Release(pos)
				s.Shutdown()
			})
			w.FlushLighting()

			type flight struct {
				arrow *entity.Arrow
				start entity.Arrow
			}
			var flights []flight
			for range 300 {
				it := newArrowEntity(s, w, 0.5, world.GroundLevel+2, 0.5, 0, 0, 0, -4, 0,
					false, entity.ArrowBaseDamage, entity.PickupDisallowed, 0, uuid.Nil,
					protocol.ItemStack{}, 0)
				applyArrowTag(it, nbt.Compound{"SoundEvent": nbt.String(sound), "NoGravity": nbt.Byte(1)})
				it.arrow.VY = -4
				flights = append(flights, flight{it.arrow, *it.arrow})
				s.registerArrow(it)
			}

			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				for _, f := range flights {
					*f.arrow = f.start
				}
				s.tickArrows()
			}
			b.StopTimer()
			for _, f := range flights {
				if !f.arrow.InGround {
					b.Fatal("arrow did not land")
				}
			}
		})
	}
}

// BenchmarkTickArrowsLivingImpact measures a piercing arrow's impact on a
// living body, including a refusal before damage and a fresh squid's hurt.
func BenchmarkTickArrowsLivingImpact(b *testing.B) {
	for _, tc := range []struct {
		name         string
		kind         entity.MobType
		invulnerable bool
	}{
		{"accepted", entity.TypeCow, false},
		{"invulnerable", entity.TypeCow, true},
		{"fresh_squid", entity.TypeSquid, false},
	} {
		b.Run(tc.name, func(b *testing.B) {
			cfg := config.Default()
			cfg.OnlineMode = false
			cfg.LevelName = b.TempDir()
			cfg.LevelType = TestFlatLevelType
			s, err := newServer(cfg, 1)
			if err != nil {
				b.Fatal(err)
			}
			dim := s.allDims()[0]
			w := dim.w
			pos := world.ChunkPos{}
			w.SetChunkForced(pos, true)
			b.Cleanup(func() {
				w.SetChunkForced(pos, false)
				s.Shutdown()
			})
			w.FlushLighting()

			y := float64(world.GroundLevel)
			id := s.spawnMobInDim(dim, tc.kind, 4.5, y, 4.5, 1, nil)
			target := s.mobByEntityID(w, id).mob
			target.Invulnerable = tc.invulnerable
			health := target.Health

			var ownerID int32
			if tc.kind != entity.TypeSquid {
				ownerID = s.spawnMobInDim(dim, entity.TypeCow, 1.5, y, 4.5, 2, nil)
			}
			it := newArrowEntity(s, w, 3.5, y+0.4, 4.5, 1, 0, 0, 0, 0, false,
				entity.ArrowBaseDamage, entity.PickupDisallowed, ownerID, uuid.Nil, protocol.ItemStack{}, 0)
			it.arrow.PierceLevel = 1 // Keep the accepted shot registered for the next iteration.
			it.arrow.RestoreLeftOwner(true)
			start := *it.arrow
			s.registerArrow(it)

			b.ReportAllocs()
			for b.Loop() {
				target.Health, target.HurtTime, target.InvulnTicks = health, 0, 0
				target.VX, target.VY, target.VZ, target.Impulse = 0, 0, 0, false
				*it.arrow = start
				s.tickArrows()
			}
			if hurt := target.Health < health; hurt == tc.invulnerable {
				b.Fatalf("target hurt = %v, invulnerable = %v", hurt, tc.invulnerable)
			}
			if tc.invulnerable && it.arrow.VX >= 0 {
				b.Fatal("arrow did not deflect off the invulnerable cow")
			}
		})
	}
}
