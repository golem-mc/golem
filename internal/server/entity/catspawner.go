package entity

import (
	"math"
	"math/rand"
)

type CatWorld interface {
	SpawnWorld
	CloseToVillage(x, y, z int32, sections int) bool
	VillageBeds(x, y, z int32, r int) int
	CatsIn(x, y, z int32, rx, ry float64) int
}

const (
	catSpawnInterval = 1200
	catSpawnNear     = 8
	catSpawnSpan     = 24
	catSpawnLoaded   = 10
	catVillageReach  = 2
	catVillageRadius = 48
	catVillageBeds   = 4
	catVillageCats   = 5
	catVillageHeight = 8
	catHutRadius     = 16
)

type CatSpawner struct {
	nextTick int
}

func (s *CatSpawner) Tick(w CatWorld, rng *rand.Rand, players []SpawnPlayer, spawn func(SpawnRequest)) {
	if s.nextTick--; s.nextTick > 0 {
		return
	}
	s.nextTick = catSpawnInterval
	var alive []SpawnPlayer
	for _, p := range players {
		if !p.Dead {
			alive = append(alive, p)
		}
	}
	if len(alive) == 0 {
		return
	}
	p := alive[rng.Intn(len(alive))]
	x := int32(catSpawnNear + rng.Intn(catSpawnSpan))
	if rng.Intn(2) == 1 {
		x = -x
	}
	z := int32(catSpawnNear + rng.Intn(catSpawnSpan))
	if rng.Intn(2) == 1 {
		z = -z
	}
	bx, by, bz := int32(math.Floor(p.X))+x, int32(math.Floor(p.Y)), int32(math.Floor(p.Z))+z
	if !w.ChunkLoadedAt(bx-catSpawnLoaded, bz-catSpawnLoaded) || !w.ChunkLoadedAt(bx+catSpawnLoaded, bz+catSpawnLoaded) ||
		!w.ChunkLoadedAt(bx-catSpawnLoaded, bz+catSpawnLoaded) || !w.ChunkLoadedAt(bx+catSpawnLoaded, bz-catSpawnLoaded) {
		return
	}
	if !spawnPositionOk(w, TypeCat, bx, by, bz) {
		return
	}
	if w.CloseToVillage(bx, by, bz, catVillageReach) {
		if w.VillageBeds(bx, by, bz, catVillageRadius) <= catVillageBeds ||
			w.CatsIn(bx, by, bz, catVillageRadius, catVillageHeight) >= catVillageCats {
			return
		}
	} else if !CatInHut(w, bx, by, bz) || w.CatsIn(bx, by, bz, catHutRadius, catVillageHeight) != 0 {
		return
	} else {
		spawn(SpawnRequest{Type: TypeCat, X: float64(bx) + 0.5, Y: float64(by), Z: float64(bz) + 0.5, Persistent: true})
		return
	}
	spawn(SpawnRequest{Type: TypeCat, X: float64(bx) + 0.5, Y: float64(by), Z: float64(bz) + 0.5})
}

func (m *Mob) IsCatNear(x, y, z int32, rx, ry float64) bool {
	if m.Type != TypeCat || !m.Alive() {
		return false
	}
	return m.mobBox().Crosses(AABB{
		minX: float64(x) - rx, minY: float64(y) - ry, minZ: float64(z) - rx,
		maxX: float64(x) + 1 + rx, maxY: float64(y) + 1 + ry, maxZ: float64(z) + 1 + rx,
	})
}
