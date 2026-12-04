package entity

import (
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type WardenSpawnWorld interface {
	BlockAt(x, y, z int32) uint16
	InBorder(x, z int32) bool
	BoxCollides(minX, minY, minZ, maxX, maxY, maxZ float64) bool
}

func WardenSpawnArea(x, y, z int32) AABB {
	width, _ := KindDims(TypeWarden)
	hw := width / 2
	return NewAABB(
		float64(x-5)+0.5-hw, float64(y-6), float64(z-5)+0.5-hw,
		float64(x+5)+0.5+hw, float64(y+6)+1, float64(z+5)+0.5+hw,
	)
}

func FindWardenSpawnSpot(w WardenSpawnWorld, x, y, z int32, intn func(int) int, bodies []SpawnBody) (int32, int32, int32, bool) {
	for range 20 {
		cx, cz := x+int32(intn(11)-5), z+int32(intn(11)-5)
		if !w.InBorder(cx, cz) {
			continue
		}
		cy := y + 6
		above := w.BlockAt(cx, cy, cz)
		for range 13 {
			cy--
			here := w.BlockAt(cx, cy, cz)
			if world.CollisionTop(above) == 0 && registry.CollisionTopFull(here) {
				fy := cy + 1
				width, height := KindDims(TypeWarden)
				fx, fz := float64(cx)+0.5, float64(cz)+0.5
				wet := blocklogic.FluidOf(w.BlockAt(cx, fy, cz)).Kind != blocklogic.FluidNone
				emergingBox := spawnBox(TypeWarden, fx, float64(fy), fz)
				emergingBox.MaxY = float64(fy) + 1
				if !wet && !w.BoxCollides(fx-width/2, float64(fy), fz-width/2, fx+width/2, float64(fy)+height, fz+width/2) &&
					!boxOverlapsBody(bodies, emergingBox) {
					return cx, fy, cz, true
				}
				break
			}
			above = here
		}
	}
	return 0, 0, 0, false
}
