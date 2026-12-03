package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/entity"
)

func BenchmarkReadMobReach(b *testing.B) {
	herd := make(entity.Mobs, 2000)
	for i := range herd {
		herd[i] = entity.NewMob(entity.TypeCow, int32(i+1), float64(i%50)*4+0.5, 64, float64(i/50)*4+0.5, int64(i))
	}
	s := new(Server)
	dims := []*dimension{{mobs: &mobHerd{herd: herd}}}
	s.dimsList.Store(&dims)
	s.readMobReach()

	b.ReportAllocs()
	for b.Loop() {
		s.readMobReach()
	}
}
