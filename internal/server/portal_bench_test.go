package server

import (
	"github.com/golem-mc/golem/registry"
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
)

func BenchmarkPlayerPortalContact(b *testing.B) {
	s, clients := newIdlePlayersBenchServer(b, 1)
	s.world.Acquire(world.ChunkPos{})
	b.Cleanup(func() { s.world.Release(world.ChunkPos{}) })
	if !s.world.SetBlock(6, world.GroundLevel, 4, rules.EndPortalState) {
		b.Fatal("placing the nearby end portal failed")
	}
	c := clients[0]
	pos := player.Position{X: 4.82, Y: world.GroundLevel, Z: 4.5}
	c.player.SetPosition(pos)
	c.tickPortal()
	for _, tc := range []struct {
		name string
		dx   float64
	}{{"standing", 0}, {"walking", 0.2}} {
		b.Run(tc.name, func(b *testing.B) {
			prev := pos
			prev.X -= tc.dx
			b.ReportAllocs()
			for b.Loop() {
				c.portalPrev = prev
				c.tickPortal()
			}
		})
	}
}

func BenchmarkHorsePortalCrossing(b *testing.B) {
	s, w := newCommandBenchServer(b, 0)
	to := s.dimensionByName(world.NetherName)
	chunk := world.ChunkPos{}
	to.w.Acquire(chunk)
	b.Cleanup(func() { to.w.Release(chunk) })
	for _, dim := range []*dimension{s.allDims()[0], to} {
		for x := int32(3); x <= 6; x++ {
			for y := int32(100); y <= 104; y++ {
				state := rules.ObsidianState
				if x > 3 && x < 6 && y > 100 && y < 104 {
					state = rules.NetherPortalX
				}
				dim.w.SetBlock(x, y, 4, state)
			}
		}
	}
	id := s.spawnMobInDim(s.allDims()[0], entity.TypeHorse, 4.5, 101, 4.5, 1, nil)
	ent := s.mobByEntityIDLocked(w, id)
	s.allDims()[0].mobs.forget(ent.mob)
	s.allDims()[0].mobs.setHerd(nil)
	tr := mobPortalTravel{ent: ent, kind: rules.PortalNether}
	s.finishMobTravel(tr)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, m := range to.mobs.herd {
			to.mobs.forget(m)
		}
		to.mobs.setHerd(nil)
		s.finishMobTravel(tr)
	}
}

func BenchmarkBoatPortalCrossing(b *testing.B) {
	s, _ := newCommandBenchServer(b, 0)
	to := s.dimensionByName(world.NetherName)
	chunk := world.ChunkPos{}
	to.w.Acquire(chunk)
	b.Cleanup(func() { to.w.Release(chunk) })
	for _, dim := range []*dimension{s.allDims()[0], to} {
		for x := int32(3); x <= 6; x++ {
			for y := int32(100); y <= 104; y++ {
				state := rules.ObsidianState
				if x > 3 && x < 6 && y > 100 && y < 104 {
					state = rules.NetherPortalX
				}
				dim.w.SetBlock(x, y, 4, state)
			}
		}
	}
	it := &boatEntity{boat: entity.NewBoat(s.nextEntity(), 4.5, 101, 4.7, 0), w: s.allDims()[0].w, kind: registry.EntityTypeOakBoat}
	s.finishBoatTravel(it, rules.PortalNether)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.boats = nil
		s.finishBoatTravel(it, rules.PortalNether)
	}
}

func BenchmarkCrossPortalsIdleHerd(b *testing.B) {
	s, w := newCommandBenchServer(b, 0)
	dim := s.allDims()[0]
	for i := range 2000 {
		s.spawnMobInDim(dim, entity.TypeCow, 1+float64(i%50), world.GroundLevel, 1+float64(i/50), int64(i), nil)
	}
	h := s.herdOf(w)
	if len(h.herd) != 2000 {
		b.Fatalf("herd holds %d mobs, want 2000", len(h.herd))
	}
	t := &mobDimTick{s: s, dim: dim, h: h, w: w}
	fx := &mobEffects{}
	t.crossPortals(fx)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		t.crossPortals(fx)
	}
}

func BenchmarkCrossPortalsMountedMobs(b *testing.B) {
	s, w := newCommandBenchServer(b, 0)
	dim := s.allDims()[0]
	h := dim.mobs
	w.SetBlock(2, 66, 2, rules.NetherPortalX)
	for i := range 1000 {
		mount := s.standMobArriving(dim, entity.TypeHusk, 2.5, 64, 2.5, int64(i), nil, false, "", false, nil)
		rider := s.standMobArriving(dim, entity.TypePig, 2.5, 66, 2.5, int64(i), nil, false, "", false, nil)
		entity.Ride(mount.mob, rider.mob)
		rider.portal.Cooldown = b.N + 100
	}
	t := &mobDimTick{s: s, dim: dim, h: h, w: w}
	fx := &mobEffects{}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		t.crossPortals(fx)
	}
}
