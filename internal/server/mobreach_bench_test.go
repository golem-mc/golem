package server

import (
	"github.com/google/uuid"
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
)

func BenchmarkReadMobReach(b *testing.B) {
	benchmarkReadMobReach(b, false)
}

func BenchmarkReadMobReachWithBoat(b *testing.B) {
	benchmarkReadMobReach(b, true)
}

func benchmarkReadMobReach(b *testing.B, withBoat bool) {
	herd := make(entity.Mobs, 2000)
	for i := range herd {
		herd[i] = entity.NewMob(entity.TypeCow, int32(i+1), float64(i%50)*4+0.5, 64, float64(i/50)*4+0.5, int64(i))
	}
	s := new(Server)
	if withBoat {
		s.boats = []*boatEntity{{boat: entity.NewBoat(int32(len(herd)+1), 0.5, 64, 0.5, 0)}}
	}
	mobs := &mobHerd{herd: herd}
	for _, m := range herd {
		mobs.chunks.Add(m, &m.Filing, entity.ChunkAt(m.X, m.Z), uuid.UUID{byte(m.ID), byte(m.ID >> 8)})
	}
	dims := []*dimension{{mobs: mobs}}
	s.dimsList.Store(&dims)
	s.readMobReach()

	b.ReportAllocs()
	for b.Loop() {
		s.readMobReach()
	}
}
